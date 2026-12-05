package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const defaultLegendImage = "/static/garden-lab-assets/kiwi-queen-v1.png"
const maxLegendUpload = 8 << 20

var legendImageRE = regexp.MustCompile(`^[a-f0-9]{64}\.png$`)

type GardenLegend struct {
	Login string `json:"login"`
	Image string `json:"image"`
}

func validLegendImage(s string) bool {
	return s == defaultLegendImage || strings.HasPrefix(s, "/garden-images/") && legendImageRE.MatchString(strings.TrimPrefix(s, "/garden-images/"))
}
func (a *App) loadGardenLegends() error {
	a.gardenLegends = map[string]GardenLegend{"kiwibern27": {Login: "kiwibern27", Image: defaultLegendImage}}
	b, err := os.ReadFile(filepath.Join(a.dir, "garden-legends.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved map[string]GardenLegend
	if json.Unmarshal(b, &saved) != nil || saved == nil || len(saved) > 100 {
		return errors.New("invalid legendary garden members")
	}
	for login, legend := range saved {
		if login != legend.Login || !shoutoutLoginRE.MatchString(login) || !validLegendImage(legend.Image) {
			return errors.New("invalid legendary garden member")
		}
	}
	a.gardenLegends = saved
	return nil
}
func (a *App) gardenLegend(m GardenMember) (GardenLegend, bool) {
	if a.isGardenBot(m.ID) {
		return GardenLegend{Login: chatBotLogin, Image: botGardenImage}, true
	}
	if a.isGardenStreamer(m.ID) {
		return GardenLegend{Login: streamerLogin, Image: streamerGardenImage}, true
	}
	legend, ok := a.gardenLegends[strings.ToLower(m.Login)]
	return legend, ok
}
func (a *App) gardenTier(m GardenMember) string {
	if _, ok := a.gardenLegend(m); ok {
		return "legend"
	}
	return gardenTier(m)
}
func (a *App) legendListLocked() []GardenLegend {
	list := []GardenLegend{}
	for _, legend := range a.gardenLegends {
		list = append(list, legend)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Login < list[j].Login })
	return list
}
func (a *App) listGardenLegends(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	respond(w, a.legendListLocked())
}

// Decode and re-encode uploads so the image route serves only bounded raster PNGs.
func decodeLegendImage(b []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || (format != "png" && format != "jpeg" && format != "gif") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2048 || cfg.Height > 2048 {
		return nil, errors.New("Use PNG, JPEG, or GIF, no larger than 2048 × 2048 pixels")
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("Cannot decode that image")
	}
	var out bytes.Buffer
	if err = png.Encode(&out, img); err != nil || out.Len() > maxLegendUpload {
		return nil, errors.New("Image is too large after processing; use a smaller image")
	}
	return out.Bytes(), nil
}
func (a *App) saveGardenLegend(w http.ResponseWriter, r *http.Request) {
	login := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.PathValue("login")), "@"))
	previous := r.URL.Query().Get("previous")
	if !shoutoutLoginRE.MatchString(login) || (previous != "" && !shoutoutLoginRE.MatchString(previous)) {
		http.Error(w, "Enter a valid Twitch username", 400)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLegendUpload)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Image upload exceeds 8 MiB", 413)
		return
	}
	var data []byte
	if len(raw) > 0 {
		data, err = decodeLegendImage(raw)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	a.legendMu.Lock()
	defer a.legendMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	old, exists := a.gardenLegends[login]
	if previous != "" && previous != login {
		if exists {
			http.Error(w, "That Twitch member already has legendary artwork", 409)
			return
		}
		old, exists = a.gardenLegends[previous]
		if !exists {
			http.Error(w, "The original legendary member no longer exists", 409)
			return
		}
	}
	if !exists && len(a.gardenLegends) >= 100 {
		http.Error(w, "Maximum 100 legendary members", 409)
		return
	}
	if len(data) == 0 && !exists {
		http.Error(w, "Choose an image for this member", 400)
		return
	}
	legend := GardenLegend{Login: login, Image: old.Image}
	created := ""
	if len(data) > 0 {
		sum := sha256.Sum256(data)
		file := hex.EncodeToString(sum[:]) + ".png"
		dir := filepath.Join(a.dir, "garden-images")
		path := filepath.Join(dir, file)
		if err = os.MkdirAll(dir, 0700); err != nil {
			http.Error(w, "Cannot create image directory", 500)
			return
		}
		if _, err = os.Stat(path); os.IsNotExist(err) {
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				http.Error(w, "Cannot read image storage", 500)
				return
			}
			total := int64(len(data))
			for _, entry := range entries {
				if info, e := entry.Info(); e == nil {
					total += info.Size()
				}
			}
			if total > 256<<20 {
				http.Error(w, "Legend image storage is full; remove an unused member first", 409)
				return
			}
			f, e := os.CreateTemp(dir, ".upload-")
			if e != nil {
				http.Error(w, "Cannot save image", 500)
				return
			}
			temp := f.Name()
			defer os.Remove(temp)
			_, e = f.Write(data)
			if e == nil {
				e = f.Sync()
			}
			closeErr := f.Close()
			if e == nil {
				e = closeErr
			}
			if e == nil {
				e = os.Rename(temp, path)
			}
			if e != nil {
				http.Error(w, "Cannot save image", 500)
				return
			}
			created = path
		} else if err != nil {
			http.Error(w, "Cannot access image storage", 500)
			return
		}
		legend.Image = "/garden-images/" + file
	}
	// Clear superseded choices while the old legend assignment still masks them.
	// If the registry write later fails, the member remains a legend; no old choice can return.
	if previous != "" && previous != login {
		if err = a.clearLegendGardenChoicesLocked(previous); err != nil {
			http.Error(w, "Cannot clear previous garden choice", 500)
			return
		}
	}
	next := maps.Clone(a.gardenLegends)
	if previous != "" {
		delete(next, previous)
	}
	next[login] = legend
	if err = writeJSON(filepath.Join(a.dir, "garden-legends.json"), next); err != nil {
		if created != "" {
			os.Remove(created)
		}
		http.Error(w, "Cannot save legendary member", 500)
		return
	}
	a.gardenLegends = next
	a.broadcastLocked("garden", a.gardenViewLocked(time.Now()))
	a.pruneLegendImagesLocked()
	respond(w, a.legendListLocked())
}
func (a *App) deleteGardenLegend(w http.ResponseWriter, r *http.Request) {
	login := r.PathValue("login")
	a.legendMu.Lock()
	defer a.legendMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.gardenLegends[login]; !ok {
		http.NotFound(w, r)
		return
	}
	if err := a.clearLegendGardenChoicesLocked(login); err != nil {
		http.Error(w, "Cannot clear previous garden choice", 500)
		return
	}
	next := maps.Clone(a.gardenLegends)
	delete(next, login)
	if err := writeJSON(filepath.Join(a.dir, "garden-legends.json"), next); err != nil {
		http.Error(w, "Cannot remove legendary member", 500)
		return
	}
	a.gardenLegends = next
	a.broadcastLocked("garden", a.gardenViewLocked(time.Now()))
	a.pruneLegendImagesLocked()
	respond(w, a.legendListLocked())
}
func (a *App) pruneLegendImagesLocked() {
	used := map[string]bool{}
	for _, legend := range a.gardenLegends {
		used[strings.TrimPrefix(legend.Image, "/garden-images/")] = true
	}
	dir := filepath.Join(a.dir, "garden-images")
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if legendImageRE.MatchString(entry.Name()) && !used[entry.Name()] {
			os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}
func (a *App) serveGardenImage(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if !legendImageRE.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(a.dir, "garden-images", file)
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
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, file, info.ModTime(), f)
}

// Becoming a legend supersedes any chosen regular character, including for absent viewers.
// Clear before removing/renaming the legend so a crash cannot resurrect the old choice.
func (a *App) clearLegendGardenChoicesLocked(login string) error {
	next := a.garden
	next.Choices = maps.Clone(next.Choices)
	next.Members = maps.Clone(next.Members)
	changed := false
	for id, choice := range next.Choices {
		if strings.EqualFold(choice.Login, login) {
			delete(next.Choices, id)
			changed = true
		}
	}
	for id, m := range next.Members {
		if strings.EqualFold(m.Login, login) && m.Character != "" {
			m.Character = ""
			next.Members[id] = m
			delete(next.Choices, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := writeJSON(filepath.Join(a.dir, "garden.json"), next); err != nil {
		return err
	}
	a.garden = next
	return nil
}
