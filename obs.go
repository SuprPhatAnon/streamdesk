package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/gorilla/websocket"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type OBSConfig struct {
	URL      string `json:"url"`
	Password string `json:"password"`
}
type OBSState struct {
	Connected bool      `json:"connected"`
	Current   string    `json:"current"`
	Scenes    []string  `json:"scenes"`
	Error     string    `json:"error"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func validateOBSURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("use a private OBS WebSocket URL, such as ws://10.1.0.252:4455")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return errors.New("OBS URL needs a valid port")
	}
	return nil
}
func (a *App) loadOBS() error {
	b, err := os.ReadFile(filepath.Join(a.dir, "obs.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.obsConfig) != nil || validateOBSURL(a.obsConfig.URL) != nil || a.obsConfig.Password == "" {
		return errors.New("invalid OBS configuration")
	}
	return os.Chmod(filepath.Join(a.dir, "obs.json"), 0600)
}
func obsPrivateDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, errors.New("invalid OBS address")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, errors.New("OBS host unavailable")
	}
	for _, ip := range ips {
		if !ip.IP.IsPrivate() && !ip.IP.IsLoopback() {
			continue
		}
		c, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return c, nil
		}
	}
	return nil, errors.New("OBS must be reachable on a private network address")
}
func obsAuth(password, salt, challenge string) string {
	secret := sha256.Sum256([]byte(password + salt))
	answer := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(secret[:]) + challenge))
	return base64.StdEncoding.EncodeToString(answer[:])
}
func openOBS(ctx context.Context, config OBSConfig) (*websocket.Conn, error) {
	if validateOBSURL(config.URL) != nil || config.Password == "" {
		return nil, errors.New("Configure OBS WebSocket first")
	}
	dialer := websocket.Dialer{NetDialContext: obsPrivateDial, HandshakeTimeout: 4 * time.Second}
	c, _, err := dialer.DialContext(ctx, config.URL, nil)
	if err != nil {
		return nil, errors.New("Cannot connect to OBS WebSocket")
	}
	ok := false
	defer func() {
		if !ok {
			c.Close()
		}
	}()
	c.SetReadLimit(1 << 20)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	var hello struct {
		Op int `json:"op"`
		D  struct {
			Authentication *struct {
				Salt      string `json:"salt"`
				Challenge string `json:"challenge"`
			} `json:"authentication"`
		} `json:"d"`
	}
	if c.ReadJSON(&hello) != nil || hello.Op != 0 {
		return nil, errors.New("OBS WebSocket v5 is required")
	}
	if hello.D.Authentication == nil {
		return nil, errors.New("Enable password authentication in OBS WebSocket settings")
	}
	auth := hello.D.Authentication
	if c.WriteJSON(map[string]any{"op": 1, "d": map[string]any{"rpcVersion": 1, "eventSubscriptions": 0, "authentication": obsAuth(config.Password, auth.Salt, auth.Challenge)}}) != nil {
		return nil, errors.New("OBS authentication failed")
	}
	var identified struct {
		Op int `json:"op"`
	}
	if c.ReadJSON(&identified) != nil || identified.Op != 2 {
		return nil, errors.New("OBS authentication failed; check its WebSocket password")
	}
	ok = true
	return c, nil
}
func obsRequest(c *websocket.Conn, kind string, data any, out any) error {
	id := randomID()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if c.WriteJSON(map[string]any{"op": 6, "d": map[string]any{"requestType": kind, "requestId": id, "requestData": data}}) != nil {
		return errors.New("OBS request failed")
	}
	var response struct {
		Op int `json:"op"`
		D  struct {
			ID     string `json:"requestId"`
			Status struct {
				Result bool `json:"result"`
			} `json:"requestStatus"`
			Data json.RawMessage `json:"responseData"`
		} `json:"d"`
	}
	if c.ReadJSON(&response) != nil || response.Op != 7 || response.D.ID != id || !response.D.Status.Result {
		return errors.New("OBS did not complete the request")
	}
	if out != nil && json.Unmarshal(response.D.Data, out) != nil {
		return errors.New("Invalid OBS response")
	}
	return nil
}
func obsSceneList(c *websocket.Conn) (OBSState, error) {
	var result struct {
		Current string `json:"currentProgramSceneName"`
		Scenes  []struct {
			Name string `json:"sceneName"`
		} `json:"scenes"`
	}
	if err := obsRequest(c, "GetSceneList", map[string]any{}, &result); err != nil {
		return OBSState{}, err
	}
	state := OBSState{Connected: true, Current: result.Current, Scenes: []string{}, UpdatedAt: time.Now()}
	for _, s := range result.Scenes {
		state.Scenes = append(state.Scenes, s.Name)
	}
	return state, nil
}
func (a *App) refreshOBS(ctx context.Context) error {
	a.obsMu.Lock()
	defer a.obsMu.Unlock()
	a.mu.Lock()
	config := a.obsConfig
	a.mu.Unlock()
	if config.URL == "" {
		return nil
	}
	c, err := openOBS(ctx, config)
	var state OBSState
	if err == nil {
		defer c.Close()
		state, err = obsSceneList(c)
	}
	if err != nil {
		state = OBSState{Error: err.Error(), Scenes: []string{}}
	}
	a.mu.Lock()
	a.obsState = state
	a.broadcastLocked("obs", state)
	a.mu.Unlock()
	return err
}
func (a *App) saveOBS(w http.ResponseWriter, r *http.Request) {
	var in OBSConfig
	if !decode(w, r, &in) {
		return
	}
	if err := validateOBSURL(in.URL); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if len(in.Password) > 1024 {
		http.Error(w, "OBS password is too long", 400)
		return
	}
	a.obsMu.Lock()
	a.mu.Lock()
	if in.Password == "" && in.URL == a.obsConfig.URL {
		in.Password = a.obsConfig.Password
	}
	if in.Password == "" {
		a.mu.Unlock()
		a.obsMu.Unlock()
		http.Error(w, "Enter the OBS WebSocket password", 400)
		return
	}
	if writeJSON(filepath.Join(a.dir, "obs.json"), in) != nil {
		a.mu.Unlock()
		a.obsMu.Unlock()
		http.Error(w, "Cannot save OBS configuration", 500)
		return
	}
	a.obsConfig = in
	a.obsState = OBSState{Error: "Connecting to OBS", Scenes: []string{}}
	a.mu.Unlock()
	a.obsMu.Unlock()
	a.refreshOBS(r.Context())
	respond(w, map[string]bool{"saved": true})
}
func (a *App) switchOBSScene(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Name == "" || len(in.Name) > 512 {
		http.Error(w, "Select a scene", 400)
		return
	}
	a.obsMu.Lock()
	defer a.obsMu.Unlock()
	a.mu.Lock()
	config := a.obsConfig
	a.mu.Unlock()
	c, err := openOBS(r.Context(), config)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	defer c.Close()
	state, err := obsSceneList(c)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	found := false
	for _, name := range state.Scenes {
		if name == in.Name {
			found = true
		}
	}
	if !found {
		http.Error(w, "Scene no longer exists; refresh OBS", 404)
		return
	}
	if err := obsRequest(c, "SetCurrentProgramScene", map[string]string{"sceneName": in.Name}, nil); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	state, err = obsSceneList(c)
	if err != nil {
		http.Error(w, "Scene change was accepted; status refresh failed", 502)
		return
	}
	a.mu.Lock()
	a.obsState = state
	a.broadcastLocked("obs", state)
	a.mu.Unlock()
	respond(w, state)
}
func (a *App) runOBS(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		a.refreshOBS(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
