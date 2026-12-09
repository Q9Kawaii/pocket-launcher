package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

//go:embed ui
var uiFS embed.FS

const cookieName = "pl_session"

// UIServer is the localhost settings server.
type UIServer struct {
	app   *App
	token string
	port  int
	host  string
	srv   *http.Server
}

func newUIServer(app *App) *UIServer {
	t, _ := newSecret()
	return &UIServer{app: app, token: b64.EncodeToString(t)}
}

func (u *UIServer) Start() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	u.port = ln.Addr().(*net.TCPAddr).Port
	u.host = fmt.Sprintf("127.0.0.1:%d", u.port)

	sub, _ := fs.Sub(uiFS, "ui")
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/state", u.handleState)
	mux.HandleFunc("/api/buttons", u.handleButtons)
	mux.HandleFunc("/api/browse", u.handleBrowse)
	mux.HandleFunc("/api/unpair", u.handleUnpair)
	mux.HandleFunc("/api/pause", u.handlePause)
	mux.HandleFunc("/api/qr", u.handleQR)
	mux.HandleFunc("/api/show", u.handleShow)
	mux.HandleFunc("/api/quit", u.handleQuit)

	u.srv = &http.Server{Handler: u.guard(mux), ReadHeaderTimeout: 10 * time.Second}
	info, _ := json.Marshal(uiInfo{Port: u.port, Token: u.token})
	if err := os.WriteFile(filepath.Join(u.app.dataDir, "ui.json"), info, 0o600); err != nil {
		ln.Close()
		return err
	}
	go u.srv.Serve(ln)
	return nil
}

func (u *UIServer) Stop() {
	if u.srv != nil {
		u.srv.Close()
	}
}

func (u *UIServer) OpenSettings() {
	shellOpen(fmt.Sprintf("http://%s/?t=%s", u.host, u.token), "", "")
}

func eq(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (u *UIServer) authed(r *http.Request) bool {
	if h := r.Header.Get("X-PL-Token"); h != "" && eq(h, u.token) {
		return true
	}
	c, err := r.Cookie(cookieName)
	return err == nil && eq(c.Value, u.token)
}

// guard enforces Host / Origin / cookie rules for every request.
func (u *UIServer) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != u.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'")

		// Token exchange: set the cookie, then redirect to a clean URL.
		if r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.Query().Get("t") != "" {
			if eq(r.URL.Query().Get("t"), u.token) {
				http.SetCookie(w, &http.Cookie{Name: cookieName, Value: u.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !u.authed(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			if o := r.Header.Get("Origin"); o != "" && o != "http://"+u.host {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				http.Error(w, "json only", http.StatusUnsupportedMediaType)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 128*1024)
		} else if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func requirePost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

type buttonView struct {
	Button
	Custom bool `json:"custom"`
}

func (u *UIServer) state() map[string]any {
	cfg := u.app.Config()
	views := make([]buttonView, 0, len(cfg.Buttons))
	for _, b := range cfg.Buttons {
		views = append(views, buttonView{Button: b, Custom: !builtinIDs[b.ID]})
	}
	return map[string]any{
		"version": version,
		"repoURL": repoURL,
		"relay":   cfg.Relay,
		"status":  u.app.relay.Status(),
		"paused":  cfg.Paused,
		"link":    u.app.pairingLink(),
		"buttons": views,
	}
}

func (u *UIServer) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, u.state())
}

func (u *UIServer) handleButtons(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var body struct {
		Buttons []Button `json:"buttons"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid JSON"})
		return
	}
	if err := u.app.setButtons(body.Buttons); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, u.state())
}

func (u *UIServer) handleBrowse(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	p, err := browseForProgram()
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if p != "" {
		if err := validateAction(Action{Type: "program", Target: p}); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
	}
	writeJSON(w, 200, map[string]string{"path": p})
}

func (u *UIServer) handleUnpair(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	if err := u.app.unpair(); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, u.state())
}

func (u *UIServer) handlePause(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var body struct {
		Paused bool `json:"paused"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid JSON"})
		return
	}
	if err := u.app.setPaused(body.Paused); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, u.state())
}

func (u *UIServer) handleQR(w http.ResponseWriter, r *http.Request) {
	png, err := qrcode.Encode(u.app.pairingLink(), qrcode.Medium, 512)
	if err != nil {
		http.Error(w, "qr failed", 500)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}

func (u *UIServer) handleShow(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	u.OpenSettings()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (u *UIServer) handleQuit(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	go func() {
		time.Sleep(100 * time.Millisecond)
		quitApp()
	}()
}
