package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const maxMediaSize int64 = 200 << 20
const maxMediaLibrary int64 = 1 << 30

var mediaFileRE = regexp.MustCompile(`^[a-f0-9]{64}-[a-zA-Z0-9_-]{1,60}\.(mp4|webm|mp3|wav|ogg)$`)
var mediaNameRE = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
var mediaTypes = map[string]string{".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".wav": "audio/wave", ".ogg": "application/ogg"}

type MediaChoice struct {
	File   string `json:"file"`
	Weight int    `json:"weight,omitempty"` // Zero (omitted) means weight 1.
}

type AlertMedia struct {
	Combined  bool          `json:"combined,omitempty"` // Draw one item across video and audio choices.
	Position  string        `json:"position,omitempty"`
	Size      int           `json:"size,omitempty"`   // Percentage of viewport width and height; zero defaults to 30.
	Timing    string        `json:"timing,omitempty"` // Empty defaults to media for redeems, fixed otherwise.
	Videos    []MediaChoice `json:"videos,omitempty"`
	Audios    []MediaChoice `json:"audios,omitempty"`
	Video     string        `json:"video"`
	Audio     string        `json:"audio"`
	Volume    int           `json:"volume"`
	MuteVideo bool          `json:"muteVideo"`
}
type BitRule struct {
	Amount int    `json:"amount"`
	Match  string `json:"match"`
	AlertRule
}
type MediaFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}

func mediaKind(id string) string {
	if ext := filepath.Ext(id); ext == ".mp4" || ext == ".webm" {
		return "video"
	}
	return "audio"
}
func validMedia(m *AlertMedia) bool {
	if m == nil {
		return true
	}
	if m.Position != "" && m.Position != "center" && !positionValid(m.Position) {
		return false
	}
	if (m.Size != 0 && (m.Size < 10 || m.Size > 50)) || (m.Timing != "" && m.Timing != "media" && m.Timing != "fixed") {
		return false
	}
	if m.Volume < 0 || m.Volume > 100 {
		return false
	}
	for _, s := range []struct{ id, kind string }{{m.Video, "video"}, {m.Audio, "audio"}} {
		if s.id != "" && (!mediaFileRE.MatchString(s.id) || mediaKind(s.id) != s.kind) {
			return false
		}
	}
	for _, pool := range []struct {
		choices []MediaChoice
		kind    string
		legacy  string
	}{{m.Videos, "video", m.Video}, {m.Audios, "audio", m.Audio}} {
		if len(pool.choices) > 50 || (len(pool.choices) > 0 && pool.legacy != "") {
			return false
		}
		seen := map[string]bool{}
		for _, c := range pool.choices {
			if !mediaFileRE.MatchString(c.File) || mediaKind(c.File) != pool.kind || c.Weight < 0 || c.Weight > 1000 || seen[c.File] {
				return false
			}
			seen[c.File] = true
		}
	}
	return true
}
func mediaIDs(m *AlertMedia) []string {
	if m == nil {
		return nil
	}
	ids := []string{m.Video, m.Audio}
	for _, pool := range [][]MediaChoice{m.Videos, m.Audios} {
		for _, c := range pool {
			ids = append(ids, c.File)
		}
	}
	return ids
}
func chooseMedia(pool []MediaChoice, fallback string, draw func(int) int) string {
	if len(pool) == 0 {
		return fallback
	}
	total := 0
	for _, c := range pool {
		total += max(1, c.Weight)
	}
	ticket := draw(total)
	for _, c := range pool {
		ticket -= max(1, c.Weight)
		if ticket < 0 {
			return c.File
		}
	}
	panic("invalid media random draw")
}

// Resolve once before broadcasting, so every overlay and history entry agrees.
func resolveMedia(m *AlertMedia) *AlertMedia {
	return resolveMediaWithDraw(m, rand.IntN)
}

func resolveMediaWithDraw(m *AlertMedia, draw func(int) int) *AlertMedia {
	if m == nil {
		return nil
	}
	resolved := *m
	if m.Combined {
		pool := make([]MediaChoice, 0, len(m.Videos)+len(m.Audios)+2)
		for _, source := range []struct {
			choices  []MediaChoice
			fallback string
		}{{m.Videos, m.Video}, {m.Audios, m.Audio}} {
			if len(source.choices) > 0 {
				pool = append(pool, source.choices...)
			} else if source.fallback != "" {
				pool = append(pool, MediaChoice{File: source.fallback})
			}
		}
		resolved.Video, resolved.Audio = "", ""
		if selected := chooseMedia(pool, "", draw); selected != "" {
			if mediaKind(selected) == "video" {
				resolved.Video = selected
			} else {
				resolved.Audio = selected
			}
		}
	} else {
		resolved.Video = chooseMedia(m.Videos, m.Video, draw)
		resolved.Audio = chooseMedia(m.Audios, m.Audio, draw)
	}
	resolved.Combined = false
	resolved.Videos, resolved.Audios = nil, nil
	return &resolved
}
func allAlertRules(s Settings) []AlertRule {
	rules := make([]AlertRule, 0, len(s.Rules)+len(s.Rewards)+len(s.BitRules))
	for _, g := range s.FirstChats {
		rules = append(rules, g.Alert)
	}
	for _, c := range s.Commands {
		if c.Alert != nil {
			rules = append(rules, *c.Alert)
		}
	}
	for _, r := range s.SubscriptionRules {
		rules = append(rules, r)
	}
	for _, r := range s.Rules {
		rules = append(rules, r)
	}
	for _, r := range s.Rewards {
		rules = append(rules, r.AlertRule)
	}
	for _, r := range s.BitRules {
		rules = append(rules, r.AlertRule)
	}
	return rules
}
func (a *App) checkMediaFiles(s Settings) error {
	for _, r := range allAlertRules(s) {
		if r.Media == nil {
			continue
		}
		for _, id := range mediaIDs(r.Media) {
			if id == "" {
				continue
			}
			f, err := os.Lstat(filepath.Join(a.dir, "media", id))
			if err != nil || !f.Mode().IsRegular() {
				return errors.New("A selected media file is missing; upload or select it again")
			}
		}
	}
	return nil
}
func (a *App) mediaFiles() ([]MediaFile, int64, error) {
	entries, err := os.ReadDir(filepath.Join(a.dir, "media"))
	if os.IsNotExist(err) {
		return []MediaFile{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	files := []MediaFile{}
	var total int64
	for _, e := range entries {
		if !mediaFileRE.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, 0, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		total += info.Size()
		files = append(files, MediaFile{e.Name(), e.Name()[65:], mediaKind(e.Name()), info.Size()})
	}
	return files, total, nil
}
func (a *App) listMedia(w http.ResponseWriter, r *http.Request) {
	a.mediaMu.Lock()
	defer a.mediaMu.Unlock()
	files, total, err := a.mediaFiles()
	if err != nil {
		http.Error(w, "Cannot read media library", 500)
		return
	}
	respond(w, map[string]any{"files": files, "bytes": total, "limit": maxMediaLibrary})
}

// Go's content sniffer recognizes ID3 tags, but not bare MPEG audio frames.
// Accept Layer III headers only; reject AAC sync words and reserved fields.
func hasMP3FrameHeader(b []byte) bool {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 {
		return false
	}
	version, layer := (b[1]>>3)&3, (b[1]>>1)&3
	bitrate, sampleRate := b[2]>>4, (b[2]>>2)&3
	return version != 1 && layer == 1 && bitrate != 0 && bitrate != 15 &&
		sampleRate != 3 && b[3]&3 != 2
}

func (a *App) uploadMedia(w http.ResponseWriter, r *http.Request) {
	a.mediaMu.Lock()
	defer a.mediaMu.Unlock()
	name := r.URL.Query().Get("name")
	ext := strings.ToLower(filepath.Ext(name))
	expected, ok := mediaTypes[ext]
	if !ok {
		http.Error(w, "Use MP4, WebM, MP3, WAV, or OGG", 400)
		return
	}
	stem := mediaNameRE.ReplaceAllString(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)), "-")
	if len(stem) > 60 {
		stem = stem[:60]
	}
	if stem == "" {
		stem = "clip"
	}
	dir := filepath.Join(a.dir, "media")
	if err := os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, "Cannot create media directory", 500)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMediaSize)
	head := make([]byte, 512)
	n, err := io.ReadFull(r.Body, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		http.Error(w, "Cannot read upload", 400)
		return
	}
	head = head[:n]
	if n == 0 || (http.DetectContentType(head) != expected && !(ext == ".mp3" && hasMP3FrameHeader(head))) {
		http.Error(w, "File contents do not match a supported media type", 400)
		return
	}
	f, err := os.CreateTemp(dir, ".upload-")
	if err != nil {
		http.Error(w, "Cannot save upload", 500)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, h), io.MultiReader(strings.NewReader(string(head)), r.Body))
	if err != nil {
		http.Error(w, "Upload failed or exceeds 200 MiB", 413)
		return
	}
	id := hex.EncodeToString(h.Sum(nil)) + "-" + stem + ext
	target := filepath.Join(dir, id)
	_, total, err := a.mediaFiles()
	if err != nil {
		http.Error(w, "Cannot read media library", 500)
		return
	}
	if _, err := os.Stat(target); os.IsNotExist(err) && total+size > maxMediaLibrary {
		http.Error(w, "Media library is full (1 GiB). Remove unused files first.", 409)
		return
	}
	if err := f.Sync(); err != nil {
		http.Error(w, "Cannot save upload", 500)
		return
	}
	if err := f.Close(); err != nil {
		http.Error(w, "Cannot save upload", 500)
		return
	}
	if err := os.Rename(f.Name(), target); err != nil {
		http.Error(w, "Cannot save upload", 500)
		return
	}
	respond(w, MediaFile{id, stem + ext, mediaKind(id), size})
}
func (a *App) serveMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("file")
	if !mediaFileRE.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(a.dir, "media", id)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", mediaTypes[filepath.Ext(id)])
	http.ServeContent(w, r, id, info.ModTime(), f)
}
func (a *App) deleteMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("file")
	if !mediaFileRE.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	a.mediaMu.Lock()
	defer a.mediaMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, rule := range allAlertRules(a.settings) {
		for _, assigned := range mediaIDs(rule.Media) {
			if assigned == id {
				http.Error(w, "This file is used by a saved alert. Remove its assignments and save first.", 409)
				return
			}
		}
	}
	if err := os.Remove(filepath.Join(a.dir, "media", id)); err != nil {
		http.NotFound(w, r)
		return
	}
	respond(w, map[string]bool{"ok": true})
}

// Exact matches take priority, otherwise use the largest matching minimum.
func selectBitsRule(s Settings, amount int) AlertRule {
	base := s.Rules["bits"]
	if !base.Enabled {
		return base
	}
	best := -1
	for _, r := range s.BitRules {
		if !r.Enabled {
			continue
		}
		if r.Match == "exact" && r.Amount == amount {
			return r.AlertRule
		}
		if r.Match == "minimum" && amount >= r.Amount && r.Amount > best {
			best = r.Amount
			base = r.AlertRule
		}
	}
	return base
}
