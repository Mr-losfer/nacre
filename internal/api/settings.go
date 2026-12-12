package api

import (
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr-losfer/nacre/internal/auth"
	"github.com/Mr-losfer/nacre/internal/store"
)

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.st.Settings())
	case http.MethodPut:
		var in store.Settings
		if !decode(w, r, &in) {
			return
		}
		if in.SessionTTLHours <= 0 || in.SessionTTLHours > 8760 {
			writeErr(w, http.StatusBadRequest, "会话保持时长需在 1-8760 小时之间")
			return
		}
		if in.FontSize < 10 || in.FontSize > 24 {
			in.FontSize = 13
		}
		if in.TerminalOpacity < 0.2 || in.TerminalOpacity > 1 {
			in.TerminalOpacity = 0.86
		}
		if in.Scrollback < 1000 || in.Scrollback > 100000 {
			in.Scrollback = 5000
		}
		if in.KeepaliveSec < 10 {
			in.KeepaliveSec = 30
		}
		if in.Theme != "paper" {
			in.Theme = "graphite"
		}
		if err := s.st.SetSettings(in); err != nil {
			writeErr(w, http.StatusInternalServerError, "保存失败")
			return
		}
		writeJSON(w, http.StatusOK, s.st.Settings())
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

func (s *Server) bgDir() string { return filepath.Join(s.st.Dir(), "bg") }

func (s *Server) handleBackground(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		limited := http.MaxBytesReader(w, r.Body, 12<<20)
		data, err := io.ReadAll(limited)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "图片过大（上限 12MB）")
			return
		}
		if len(data) < 64 {
			writeErr(w, http.StatusBadRequest, "图片内容为空")
			return
		}
		ct := http.DetectContentType(data)
		ext := ""
		switch ct {
		case "image/jpeg":
			ext = ".jpg"
		case "image/png":
			ext = ".png"
		case "image/webp":
			ext = ".webp"
		case "image/gif":
			ext = ".gif"
		default:
			writeErr(w, http.StatusBadRequest, "仅支持 JPG / PNG / WebP / GIF")
			return
		}
		name := "bg-" + auth.RandomToken(9) + ext
		if err := os.MkdirAll(s.bgDir(), 0o750); err != nil {
			writeErr(w, http.StatusInternalServerError, "无法保存")
			return
		}
		if err := os.WriteFile(filepath.Join(s.bgDir(), name), data, 0o640); err != nil {
			writeErr(w, http.StatusInternalServerError, "无法保存")
			return
		}
		cfg := s.st.Settings()
		old := strings.TrimPrefix(cfg.Background, "image:")
		cfg.Background = "image:" + name
		if err := s.st.SetSettings(cfg); err != nil {
			writeErr(w, http.StatusInternalServerError, "无法保存设置")
			return
		}
		if old != "" && old != name {
			_ = os.Remove(filepath.Join(s.bgDir(), filepath.Base(old)))
		}
		writeJSON(w, http.StatusOK, cfg)
	case http.MethodDelete:
		cfg := s.st.Settings()
		if name := strings.TrimPrefix(cfg.Background, "image:"); name != "" && strings.HasPrefix(cfg.Background, "image:") {
			_ = os.Remove(filepath.Join(s.bgDir(), filepath.Base(name)))
		}
		cfg.Background = ""
		_ = s.st.SetSettings(cfg)
		writeJSON(w, http.StatusOK, cfg)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

func (s *Server) handleBackgroundFile(w http.ResponseWriter, r *http.Request, name string) {
	name = filepath.Base(path.Clean("/" + name))
	if name == "." || name == "/" || strings.Contains(name, "..") {
		writeErr(w, http.StatusBadRequest, "非法文件")
		return
	}
	full := filepath.Join(s.bgDir(), name)
	f, err := os.Open(full)
	if err != nil {
		writeErr(w, http.StatusNotFound, "图片不存在")
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy",
		"default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; "+
			"script-src 'self'; font-src 'self' data:; connect-src 'self' ws: wss:; frame-ancestors *")
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p == "" || p == "." {
		p = "index.html"
	}
	// Assets are not content-hashed, so every load revalidates. It is a few
	// hundred kilobytes on a LAN; correctness beats a stale UI after upgrade.
	w.Header().Set("Cache-Control", "no-cache")
	data, err := fsRead(s.static, p)
	if err != nil {
		p = "index.html"
		w.Header().Set("Cache-Control", "no-cache")
		data, err = fsRead(s.static, p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	if strings.HasSuffix(p, ".js") {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	}
	if strings.HasSuffix(p, ".css") {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	if strings.HasSuffix(p, ".html") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	http.ServeContent(w, r, p, time.Time{}, strings.NewReader(string(data)))
}
