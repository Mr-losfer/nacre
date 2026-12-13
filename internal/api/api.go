package api

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr-losfer/nacre/internal/auth"
	"github.com/Mr-losfer/nacre/internal/config"
	"github.com/Mr-losfer/nacre/internal/sshx"
	"github.com/Mr-losfer/nacre/internal/store"
	"github.com/Mr-losfer/nacre/internal/update"
	webassets "github.com/Mr-losfer/nacre/web"
)

type Server struct {
	cfg     config.Config
	st      *store.Store
	mgr     *sshx.Manager
	authm   *auth.Manager
	static  fs.FS
	started time.Time
	version string
	upd     *update.Checker

	updMu      sync.Mutex
	updRunning bool

	limMu sync.Mutex
	lim   map[string]*attempt
}

type attempt struct {
	fails int
	until time.Time
}

func New(cfg config.Config, st *store.Store, mgr *sshx.Manager, version string) (*Server, error) {
	sub, err := fs.Sub(webassets.FS, "static")
	if err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if b, err := os.ReadFile(path.Join(st.Dir(), "cookie.key")); err == nil && len(b) >= 32 {
		key = b[:32]
	} else {
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		_ = os.WriteFile(path.Join(st.Dir(), "cookie.key"), key, 0o600)
	}
	return &Server{
		cfg:     cfg,
		st:      st,
		mgr:     mgr,
		authm:   auth.New(key, st.Epoch, 30*24*time.Hour),
		static:  sub,
		started: time.Now(),
		version: version,
		upd:     update.New(),
		lim:     make(map[string]*attempt),
	}, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/healthz" {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok"))
		return
	}
	if !strings.HasPrefix(p, "/api/") {
		s.serveStatic(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")

	// Public endpoints
	switch p {
	case "/api/state":
		s.handleState(w, r)
		return
	case "/api/setup":
		s.handleSetup(w, r)
		return
	case "/api/auth/login":
		s.handleLogin(w, r)
		return
	}

	if !s.authed(r) {
		writeErr(w, http.StatusUnauthorized, "登录状态已失效，请重新登录")
		return
	}
	if r.Method != http.MethodGet && r.Header.Get("X-LS-SSH") == "" && r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		// Cheap CSRF guard: cross-site forms cannot set custom headers.
		if r.Header.Get("X-Requested-With") == "" && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			writeErr(w, http.StatusForbidden, "缺少请求标识")
			return
		}
	}

	segs := splitPath(p)
	switch {
	case p == "/api/auth/logout":
		s.handleLogout(w, r)
	case p == "/api/auth/password":
		s.handlePassword(w, r)
	case p == "/api/connections":
		s.handleConnections(w, r)
	case len(segs) == 3 && segs[1] == "connections" && segs[2] == "test":
		s.handleConnectionTestDraft(w, r)
	case len(segs) >= 3 && segs[1] == "connections":
		s.handleConnection(w, r, segs[2:])
	case p == "/api/sessions":
		s.handleSessions(w, r)
	case len(segs) == 3 && segs[1] == "sessions":
		s.handleSession(w, r, segs[2])
	case p == "/api/ws":
		s.handleWS(w, r)
	case p == "/api/files":
		s.handleFiles(w, r)
	case p == "/api/files/list":
		s.handleFileList(w, r)
	case p == "/api/files/read":
		s.handleFileRead(w, r)
	case p == "/api/files/write":
		s.handleFileWrite(w, r)
	case p == "/api/files/download":
		s.handleFileDownload(w, r)
	case p == "/api/files/upload":
		s.handleFileUpload(w, r)
	case p == "/api/files/mkdir":
		s.handleFileMkdir(w, r)
	case p == "/api/files/rename":
		s.handleFileRename(w, r)
	case p == "/api/files/delete":
		s.handleFileDelete(w, r)
	case p == "/api/settings":
		s.handleSettings(w, r)
	case p == "/api/settings/background":
		s.handleBackground(w, r)
	case len(segs) == 3 && segs[1] == "background":
		s.handleBackgroundFile(w, r, segs[2])
	case p == "/api/snippets":
		s.handleSnippets(w, r)
	case p == "/api/snippets/reset":
		s.handleSnippetsReset(w, r)
	case len(segs) >= 3 && segs[1] == "snippets":
		s.handleSnippet(w, r, segs[2])
	case p == "/api/ai/config":
		s.handleAIConfig(w, r)
	case p == "/api/ai/chat":
		s.handleAIChat(w, r)
	case p == "/api/exec":
		s.handleExec(w, r)
	case p == "/api/update":
		s.handleUpdate(w, r)
	case p == "/api/update/check":
		s.handleUpdateCheck(w, r)
	case p == "/api/update/apply":
		s.handleUpdateApply(w, r)
	case p == "/api/update/skip":
		s.handleUpdateSkip(w, r)
	case p == "/api/export":
		s.handleExport(w, r)
	case p == "/api/import":
		s.handleImport(w, r)
	default:
		writeErr(w, http.StatusNotFound, "接口不存在")
	}
}

func splitPath(p string) []string {
	return strings.Split(strings.Trim(p, "/"), "/")
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		log.Printf("json encode: %v", err)
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "请求内容格式不正确")
		return false
	}
	return true
}

func (s *Server) authed(r *http.Request) bool {
	c, err := r.Cookie(auth.CookieName)
	if err != nil {
		return false
	}
	return s.authm.Verify(c.Value)
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, tok string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    tok,
		Path:     "/",
		Expires:  exp,
		MaxAge:   int(time.Until(exp).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return host
}

func (s *Server) blocked(ip string) (bool, int) {
	s.limMu.Lock()
	defer s.limMu.Unlock()
	a, ok := s.lim[ip]
	if !ok {
		return false, 0
	}
	if time.Now().Before(a.until) {
		return true, int(time.Until(a.until).Seconds()) + 1
	}
	if time.Now().After(a.until.Add(10 * time.Minute)) {
		delete(s.lim, ip)
	}
	return false, 0
}

func (s *Server) fail(ip string) {
	s.limMu.Lock()
	defer s.limMu.Unlock()
	a := s.lim[ip]
	if a == nil {
		a = &attempt{}
		s.lim[ip] = a
	}
	a.fails++
	if a.fails >= 8 {
		a.until = time.Now().Add(5 * time.Minute)
		a.fails = 0
	}
}

func (s *Server) clearFails(ip string) {
	s.limMu.Lock()
	delete(s.lim, ip)
	s.limMu.Unlock()
}

func atoi(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}
