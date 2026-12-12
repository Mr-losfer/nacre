package api

import (
	"net/http"
	"strings"

	"github.com/Mr-losfer/nacre/internal/sshx"
)

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"sessions": s.mgr.List()})
	case http.MethodPost:
		s.createSession(w, r)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

type sessionInput struct {
	ConnectionID string `json:"connectionId"`
	Local        bool   `json:"local"`
	User         string `json:"user"`
	Password     string `json:"password"`
	Port         int    `json:"port"`
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var in sessionInput
	if !decode(w, r, &in) {
		return
	}
	var t sshx.Target

	if in.Local {
		port := in.Port
		if port == 0 {
			port = s.cfg.LocalPort
		}
		user := strings.TrimSpace(in.User)
		if user == "" {
			user = "root"
		}
		if in.Password == "" {
			writeErr(w, http.StatusBadRequest, "请输入本机登录密码")
			return
		}
		t = sshx.Target{
			Name: "本机", Host: s.cfg.LocalHost, Port: port, User: user,
			Auth: "password", Password: in.Password, Local: true,
		}
	} else {
		if in.ConnectionID == "" {
			writeErr(w, http.StatusBadRequest, "请选择服务器")
			return
		}
		c, err := s.st.GetConnection(in.ConnectionID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "服务器不存在")
			return
		}
		sec := s.st.SecretFor(c)
		t = sshx.Target{
			ConnID: c.ID, Name: c.Name, Host: c.Host, Port: c.Port, User: c.User,
			Auth: c.Auth, Password: sec.Password, PrivateKey: sec.PrivateKey, Passphrase: sec.Passphrase,
		}
		if msg := validateTarget(t); msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
	}

	// Reuse a live session for the same target: persistent sessions are the
	// point, so clicking a host twice should reattach, not duplicate.
	for _, info := range s.mgr.List() {
		if (!in.Local && info.ConnectionID != "" && info.ConnectionID == t.ConnID) ||
			(in.Local && info.Local && info.User == t.User && info.Host == t.Host) {
			if sess := s.mgr.Get(info.ID); sess != nil && !sess.Closed() {
				writeJSON(w, http.StatusOK, map[string]any{"session": info, "ws": "/api/ws?id=" + info.ID, "reused": true})
				return
			}
		}
	}

	sess, err := s.mgr.Create(t)
	if err != nil {
		writeErr(w, http.StatusBadGateway, humanErr(err))
		return
	}
	if t.ConnID != "" {
		s.st.TouchConnection(t.ConnID)
	}
	info := s.mgr.Info(sess)
	writeJSON(w, http.StatusOK, map[string]any{"session": info, "ws": "/api/ws?id=" + info.ID})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if !s.mgr.Close(id) {
		writeErr(w, http.StatusNotFound, "会话不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func humanErr(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "unable to authenticate"):
		return "认证失败：用户名或密码不正确"
	case strings.Contains(msg, "connection refused"):
		return "连接被拒绝：目标 SSH 服务未启动"
	case strings.Contains(msg, "i/o timeout"):
		return "连接超时，请检查网络"
	case strings.Contains(msg, "no such host"):
		return "域名解析失败"
	}
	return msg
}
