package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/Mr-losfer/nacre/internal/sshx"
	"github.com/Mr-losfer/nacre/internal/store"
)

type connInput struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	Auth       string `json:"auth"`
	Password   string `json:"password"`
	PrivateKey string `json:"privateKey"`
	Passphrase string `json:"passphrase"`
	Color      string `json:"color"`
	Note       string `json:"note"`
	KeepSecret bool   `json:"keepSecret"`
}

type connOut struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Host       string    `json:"host"`
	Port       int       `json:"port"`
	User       string    `json:"user"`
	Auth       string    `json:"auth"`
	Color      string    `json:"color,omitempty"`
	Note       string    `json:"note,omitempty"`
	HasSecret  bool      `json:"hasSecret"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

func toOut(c *store.Connection) connOut {
	return connOut{
		ID: c.ID, Name: c.Name, Host: c.Host, Port: c.Port, User: c.User,
		Auth: c.Auth, Color: c.Color, Note: c.Note, HasSecret: c.HasSecret || c.Secret != "",
		CreatedAt: c.CreatedAt, LastUsedAt: c.LastUsedAt,
	}
}

func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list := s.st.ListConnections()
		out := make([]connOut, 0, len(list))
		for _, c := range list {
			out = append(out, toOut(c))
		}
		writeJSON(w, http.StatusOK, map[string]any{"connections": out})
	case http.MethodPost:
		var in connInput
		if !decode(w, r, &in) {
			return
		}
		if msg := validateConn(&in); msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		c := &store.Connection{
			Name: strings.TrimSpace(in.Name), Host: strings.TrimSpace(in.Host),
			Port: in.Port, User: strings.TrimSpace(in.User), Auth: in.Auth,
			Color: in.Color, Note: in.Note, CreatedAt: time.Now(),
		}
		saved, err := s.st.UpsertConnection(c, store.Secret{Password: in.Password, PrivateKey: in.PrivateKey, Passphrase: in.Passphrase})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "保存失败")
			return
		}
		writeJSON(w, http.StatusOK, toOut(saved))
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

func (s *Server) handleConnection(w http.ResponseWriter, r *http.Request, rest []string) {
	id := rest[0]
	if len(rest) > 1 && rest[1] == "test" {
		s.handleConnectionTest(w, r, id)
		return
	}
	switch r.Method {
	case http.MethodPut:
		old, err := s.st.GetConnection(id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "服务器不存在")
			return
		}
		var in connInput
		if !decode(w, r, &in) {
			return
		}
		in.ID = id
		if msg := validateConn(&in); msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		c := &store.Connection{
			ID: id, Name: strings.TrimSpace(in.Name), Host: strings.TrimSpace(in.Host),
			Port: in.Port, User: strings.TrimSpace(in.User), Auth: in.Auth,
			Color: in.Color, Note: in.Note, CreatedAt: old.CreatedAt, Secret: old.Secret,
		}
		// Empty secret means "keep the stored one" unless the user explicitly
		// switched auth type, in which case the old blob is stale.
		sec := store.Secret{}
		if in.Auth != old.Auth || in.Password != "" || in.PrivateKey != "" {
			sec = store.Secret{Password: in.Password, PrivateKey: in.PrivateKey, Passphrase: in.Passphrase}
		}
		saved, err := s.st.UpsertConnection(c, sec)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "保存失败")
			return
		}
		writeJSON(w, http.StatusOK, toOut(saved))
	case http.MethodDelete:
		if err := s.st.DeleteConnection(id); err != nil {
			writeErr(w, http.StatusNotFound, "服务器不存在")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

func (s *Server) handleConnectionTest(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	var in connInput
	_ = decodeEmpty(r, &in)
	c, err := s.st.GetConnection(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "服务器不存在")
		return
	}
	sec := s.st.SecretFor(c)
	if in.Password != "" {
		sec.Password = in.Password
	}
	if in.PrivateKey != "" {
		sec.PrivateKey = in.PrivateKey
		sec.Passphrase = in.Passphrase
	}
	t := sshx.Target{
		ConnID: c.ID, Name: c.Name, Host: c.Host, Port: c.Port, User: c.User,
		Auth: c.Auth, Password: sec.Password, PrivateKey: sec.PrivateKey, Passphrase: sec.Passphrase,
	}
	if msg := validateTarget(t); msg != "" {
		writeJSON(w, http.StatusOK, sshx.TestResult{OK: false, Message: msg})
		return
	}
	writeJSON(w, http.StatusOK, sshx.Test(t))
}

func (s *Server) handleConnectionTestDraft(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	var in connInput
	if !decode(w, r, &in) {
		return
	}
	sec := store.Secret{Password: in.Password, PrivateKey: in.PrivateKey, Passphrase: in.Passphrase}
	if in.ID != "" && in.Password == "" && in.PrivateKey == "" {
		if old, err := s.st.GetConnection(in.ID); err == nil {
			sec = s.st.SecretFor(old)
		}
	}
	t := sshx.Target{
		Host: strings.TrimSpace(in.Host), Port: in.Port, User: strings.TrimSpace(in.User),
		Auth: in.Auth, Password: sec.Password, PrivateKey: sec.PrivateKey, Passphrase: sec.Passphrase,
	}
	if msg := validateTarget(t); msg != "" {
		writeJSON(w, http.StatusOK, sshx.TestResult{OK: false, Message: msg})
		return
	}
	writeJSON(w, http.StatusOK, sshx.Test(t))
}

func validateConn(in *connInput) string {
	if strings.TrimSpace(in.Name) == "" {
		return "请填写名称"
	}
	if strings.TrimSpace(in.Host) == "" {
		return "请填写主机地址"
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.Port < 1 || in.Port > 65535 {
		return "端口需在 1-65535 之间"
	}
	if strings.TrimSpace(in.User) == "" {
		return "请填写用户名"
	}
	if in.Auth != "key" {
		in.Auth = "password"
	}
	return ""
}

func validateTarget(t sshx.Target) string {
	if t.Host == "" {
		return "请填写主机地址"
	}
	if t.User == "" {
		return "请填写用户名"
	}
	if t.Port == 0 {
		t.Port = 22
	}
	if t.Auth == "key" && t.PrivateKey == "" {
		return "请粘贴私钥内容"
	}
	if t.Auth != "key" && t.Password == "" {
		return "请填写登录密码"
	}
	return ""
}
