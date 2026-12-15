package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

const sessionCookieName = "mwp_session"

type authenticator struct {
	mu    sync.RWMutex
	token string
	sig   string
}

func newAuthenticator(token string) *authenticator {
	a := &authenticator{}
	a.SetToken(token)
	return a
}

func (a *authenticator) SetToken(token string) {
	token = strings.TrimSpace(token)
	var sig string
	if token != "" {
		mac := hmac.New(sha256.New, []byte("mihomo-web-panel-session-v1"))
		mac.Write([]byte(token))
		sig = hex.EncodeToString(mac.Sum(nil))
	}
	a.mu.Lock()
	a.token = token
	a.sig = sig
	a.mu.Unlock()
}

func (a *authenticator) snapshot() (token, sig string) {
	a.mu.RLock()
	token, sig = a.token, a.sig
	a.mu.RUnlock()
	return token, sig
}

func (a *authenticator) enabled() bool {
	tok, _ := a.snapshot()
	return tok != ""
}

func (a *authenticator) validToken(candidate string) bool {
	tok, _ := a.snapshot()
	if tok == "" {
		return true
	}
	c := strings.TrimSpace(candidate)
	if len(c) != len(tok) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c), []byte(tok)) == 1
}

func (a *authenticator) isAuthenticated(r *http.Request) bool {
	tok, sig := a.snapshot()
	if tok == "" {
		return true
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
		if a.validToken(authz[7:]) {
			return true
		}
	}
	if c, err := r.Cookie(sessionCookieName); err == nil {
		if len(c.Value) == len(sig) && subtle.ConstantTimeCompare([]byte(c.Value), []byte(sig)) == 1 {
			return true
		}
	}
	return false
}

func (a *authenticator) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.enabled() {
			next.ServeHTTP(w, r)
			return
		}
		// Allow static UI assets and auth endpoints without prior authentication.
		if !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/auth/") {
			next.ServeHTTP(w, r)
			return
		}
		if !a.isAuthenticated(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *authenticator) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{
		"auth_required": a.enabled(),
		"authenticated": a.isAuthenticated(r),
	})
}

func (a *authenticator) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !a.enabled() {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if !a.validToken(body.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "invalid token"})
		return
	}
	_, sig := a.snapshot()
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sig,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *authenticator) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
