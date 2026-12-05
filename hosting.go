package main

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

func loadPrivateSecret(path string) (string, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		secret := randomID()
		if err := writeJSON(path, secret); err != nil {
			return "", errors.New("Cannot save private server secret")
		}
		return secret, nil
	}
	var secret string
	if err != nil || json.Unmarshal(b, &secret) != nil || len(secret) < 32 {
		return "", errors.New("Invalid private server secret")
	}
	if err := os.Chmod(path, 0600); err != nil {
		return "", errors.New("Cannot secure private server secret")
	}
	return secret, nil
}

func (a *App) setupHosting(origin string) error {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("public URL must be an HTTPS origin without a path")
	}
	a.publicURL = origin
	a.overlaySecret, err = loadPrivateSecret(filepath.Join(a.dir, "overlay-secret.json"))
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(a.dir, "admin-auth.json"))
	if os.IsNotExist(err) {
		return nil
	} // Fail closed until a password is configured.
	if err != nil || json.Unmarshal(b, &a.adminAuth) != nil || len(a.adminAuth.Salt) != 48 || len(a.adminAuth.Hash) != 64 {
		return errors.New("Invalid dashboard authentication file")
	}
	return os.Chmod(filepath.Join(a.dir, "admin-auth.json"), 0600)
}

func (a *App) authenticate(w http.ResponseWriter, r *http.Request) bool {
	if a.publicURL == "" {
		return true
	}
	// The dedicated proxy supplies this header, and the app only listens on
	// loopback. Exclude cluster/node addresses so SNAT fails closed.
	if raw := r.Header.Get("X-Streamdesk-Client-IP"); raw != "" {
		ip := net.ParseIP(raw)
		_, private, _ := net.ParseCIDR("10.0.0.0/8")
		_, pods, _ := net.ParseCIDR("10.42.0.0/16")
		_, services, _ := net.ParseCIDR("10.43.0.0/16")
		if ip == nil || !private.Contains(ip) || pods.Contains(ip) || services.Contains(ip) || ip.Equal(net.ParseIP("10.80.0.85")) {
			http.Error(w, "Private network required", 403)
			return false
		}
	} else {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			http.Error(w, "Private proxy required", 403)
			return false
		}
	}
	if a.authenticateOverlay(w, r) {
		return true
	}
	username, password, ok := r.BasicAuth()
	valid := false
	if ok && username == "bryan" && len(password) <= 1024 && a.adminAuth.Hash != "" {
		derived, err := pbkdf2.Key(sha256.New, password, []byte(a.adminAuth.Salt), 600000, 32)
		if err == nil {
			valid = subtle.ConstantTimeCompare([]byte(hex.EncodeToString(derived)), []byte(a.adminAuth.Hash)) == 1
		}
	}
	if !valid {
		w.Header().Set("WWW-Authenticate", `Basic realm="Streamdesk", charset="UTF-8"`)
		http.Error(w, "Authentication required", 401)
		return false
	}
	return true
}

// Dashboard passwords are accepted only via stdin by the local administrative
// command. The server stores a salted hash and never provides password export.
type dashboardAuth struct {
	Salt string `json:"salt"`
	Hash string `json:"hash"`
}

func setDashboardPassword(dir, password string) error {
	if len(password) < 16 || len(password) > 1024 {
		return errors.New("Use a dashboard password between 16 and 1024 characters")
	}
	salt := randomID()
	hash, err := pbkdf2.Key(sha256.New, password, []byte(salt), 600000, 32)
	if err != nil {
		return errors.New("Cannot derive dashboard password hash")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("Cannot create private data directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return errors.New("Cannot secure private data directory")
	}
	return writeJSON(filepath.Join(dir, "admin-auth.json"), dashboardAuth{Salt: salt, Hash: hex.EncodeToString(hash)})
}
