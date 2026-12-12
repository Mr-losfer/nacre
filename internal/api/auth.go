package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/Mr-losfer/nacre/internal/auth"
)

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	host, _ := osHostname()
	writeJSON(w, http.StatusOK, map[string]any{
		"needsSetup":  !s.st.HasPassword(),
		"authed":      s.authed(r),
		"version":     s.cfg.Version,
		"mode":        s.cfg.Mode,
		"hostname":    host,
		"localHost":   s.cfg.LocalHost,
		"localPort":   s.cfg.LocalPort,
		"startedAt":   s.started.Unix(),
		"time":        time.Now().Unix(),
		"maxSessions": 24,
	})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if s.st.HasPassword() {
		writeErr(w, http.StatusConflict, "访问密码已设置")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Password = strings.TrimSpace(in.Password)
	if len(in.Password) < 6 {
		writeErr(w, http.StatusBadRequest, "密码至少 6 位")
		return
	}
	if err := s.st.SetPassword(in.Password); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	tok, exp := s.authm.Issue()
	s.setCookie(w, r, tok, exp)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	ip := clientIP(r)
	if blocked, wait := s.blocked(ip); blocked {
		w.Header().Set("Retry-After", itoa(wait))
		writeErr(w, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !s.st.CheckPassword(in.Password) {
		s.fail(ip)
		time.Sleep(220 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "访问密码不正确")
		return
	}
	s.clearFails(ip)
	tok, exp := s.authm.Issue()
	s.setCookie(w, r, tok, exp)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	var in struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !s.st.CheckPassword(in.Current) {
		time.Sleep(200 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "当前密码不正确")
		return
	}
	in.Next = strings.TrimSpace(in.Next)
	if len(in.Next) < 6 {
		writeErr(w, http.StatusBadRequest, "新密码至少 6 位")
		return
	}
	if err := s.st.SetPassword(in.Next); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	tok, exp := s.authm.Issue()
	s.setCookie(w, r, tok, exp)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
