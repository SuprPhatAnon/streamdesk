package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func legendPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	img.Set(10, 10, color.NRGBA{R: 255, A: 128})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestLegendUploadLifecycle(t *testing.T) {
	a, e, now := gardenFixture(t)
	a.captureGardenLocked(e, now)
	data := legendPNG(t)
	if w := request(a, "PUT", "/api/garden/legends/gardenfriend", string(data), "", ""); w.Code != 403 {
		t.Fatal("upload mutation guard")
	}
	w := request(a, "PUT", "/api/garden/legends/GardenFriend", string(data), "", "1")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	legend := a.gardenLegends["gardenfriend"]
	if !strings.HasPrefix(legend.Image, "/garden-images/") {
		t.Fatal("no uploaded image")
	}
	view := a.gardenViewLocked(now)
	if len(view.Plants) != 1 || view.Plants[0].Tier != "legend" || view.Plants[0].Image != legend.Image {
		t.Fatal("active member not promoted")
	}
	gardenSend(t, a, e, "!change carrot", now)
	if a.garden.Members[e.ChatterID].Character == "carrot" {
		t.Fatal("custom legend changed via chat")
	}
	if w = request(a, "GET", legend.Image, "", "", ""); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal("image route")
	}
	decoded, err := png.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, alpha := decoded.At(10, 10).RGBA()
	if alpha == 0 || alpha == 65535 {
		t.Fatal("transparency lost")
	}
	for _, path := range []string{filepath.Join(a.dir, "garden-legends.json"), filepath.Join(a.dir, strings.TrimPrefix(legend.Image, "/"))} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("private file permissions")
		}
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil || b.gardenLegends["gardenfriend"] != legend {
		t.Fatal("legend lost after restart")
	}
	if w = request(a, "PUT", "/api/garden/legends/newlogin?previous=gardenfriend", "", "", "1"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, ok := a.gardenLegends["gardenfriend"]; ok || a.gardenLegends["newlogin"].Image != legend.Image {
		t.Fatal("rename failed")
	}
	if a.gardenViewLocked(now).Plants[0].Tier == "legend" {
		t.Fatal("renamed member still legend")
	}
	if w = request(a, "DELETE", "/api/garden/legends/newlogin", "", "", "1"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w = request(a, "GET", legend.Image, "", "", ""); w.Code != 404 {
		t.Fatal("unused image not removed")
	}
	request(a, "DELETE", "/api/garden/legends/kiwibern27", "", "", "1")
	b, err = newApp(a.dir, a.addr)
	if err != nil || len(b.gardenLegends) != 0 {
		t.Fatal("deleted default returned")
	}
}
func TestLegendUploadValidationAndRollback(t *testing.T) {
	a := testApp(t)
	data := legendPNG(t)
	for _, tc := range []struct{ path, body string }{{"/api/garden/legends/user", ""}, {"/api/garden/legends/bad-name", string(data)}, {"/api/garden/legends/user", "<svg onload='alert(1)'></svg>"}, {"/api/garden/legends/user?previous=missing", string(data)}} {
		if w := request(a, "PUT", tc.path, tc.body, "", "1"); w.Code < 400 {
			t.Fatal("invalid upload accepted")
		}
	}
	huge := image.NewNRGBA(image.Rect(0, 0, 2049, 1))
	var b bytes.Buffer
	png.Encode(&b, huge)
	if _, err := decodeLegendImage(b.Bytes()); err == nil {
		t.Fatal("dimension limit bypassed")
	}
	if w := request(a, "PUT", "/api/garden/legends/user", strings.Repeat("a", maxLegendUpload+1), "", "1"); w.Code != 413 {
		t.Fatal("upload limit")
	}
	if err := os.Mkdir(filepath.Join(a.dir, "garden-legends.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if w := request(a, "PUT", "/api/garden/legends/user", string(data), "", "1"); w.Code != 500 {
		t.Fatal("failed registry write accepted")
	}
	if len(a.gardenLegends) != 1 {
		t.Fatal("failed save mutated registry")
	}
	entries, _ := os.ReadDir(filepath.Join(a.dir, "garden-images"))
	if len(entries) != 0 {
		t.Fatal("failed save leaked image")
	}
}
func TestLegendSharedImagesAndOBSScope(t *testing.T) {
	a := testApp(t)
	data := legendPNG(t)
	for _, login := range []string{"one", "two"} {
		if w := request(a, "PUT", "/api/garden/legends/"+login, string(data), "", "1"); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	path := a.gardenLegends["one"].Image
	request(a, "DELETE", "/api/garden/legends/one", "", "", "1")
	if w := request(a, "GET", path, "", "", ""); w.Code != 200 {
		t.Fatal("shared image deleted")
	}
	a.setupHosting("https://phatstream.phat.wtf")
	for _, tc := range []struct {
		path, method string
		want         int
	}{{path, "GET", 200}, {"/api/garden/legends", "GET", 401}, {"/api/garden/legends/two", "DELETE", 401}, {"/garden-images/../garden-legends.json", "GET", 401}} {
		r := httptest.NewRequest(tc.method, a.publicURL+tc.path, nil)
		r.Header.Set("X-Streamdesk-Client-IP", "10.1.0.252")
		r.Header.Set("X-Streamdesk", "1")
		r.AddCookie(&http.Cookie{Name: overlayCookie, Value: a.overlaySecret})
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
	a.mu.Lock()
	payload, _ := json.Marshal(map[string]any{"type": "snapshot", "data": a.snapshotLocked()})
	a.mu.Unlock()
	if strings.Contains(string(overlayMessage(payload)), "gardenLegends") {
		t.Fatal("registry exposed in OBS feed")
	}
}
