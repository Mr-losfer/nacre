package sshx

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Mr-losfer/nacre/internal/config"
	"github.com/Mr-losfer/nacre/internal/store"
	"golang.org/x/crypto/ssh"
)

const maxSessions = 24

var ErrTooMany = errors.New("同时打开的会话过多，请先关闭一些会话")

type Info struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Host         string    `json:"host"`
	Port         int       `json:"port"`
	User         string    `json:"user"`
	ConnectionID string    `json:"connectionId,omitempty"`
	Local        bool      `json:"local"`
	CreatedAt    time.Time `json:"createdAt"`
	LastActiveAt time.Time `json:"lastActiveAt"`
	Attached     int       `json:"attached"`
	TTLSeconds   int64     `json:"ttlSeconds"`
}

type Manager struct {
	mu       sync.Mutex
	sessions map[string]*Session
	order    []string
	st       *store.Store
	cfg      config.Config
}

func NewManager(st *store.Store, cfg config.Config) *Manager {
	return &Manager{sessions: make(map[string]*Session), st: st, cfg: cfg}
}

func (m *Manager) TTL() time.Duration {
	h := m.st.Settings().SessionTTLHours
	if h <= 0 {
		h = 24
	}
	return time.Duration(h * float64(time.Hour))
}

func (m *Manager) Create(t Target) (*Session, error) {
	m.mu.Lock()
	if len(m.sessions) >= maxSessions {
		m.mu.Unlock()
		return nil, ErrTooMany
	}
	m.mu.Unlock()

	client, err := Dial(t)
	if err != nil {
		return nil, err
	}
	shell, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	cols, rows := 110, 32
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}
	if err := shell.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		_ = shell.Close()
		_ = client.Close()
		return nil, err
	}
	stdin, err := shell.StdinPipe()
	if err != nil {
		_ = shell.Close()
		_ = client.Close()
		return nil, err
	}
	stdout, err := shell.StdoutPipe()
	if err != nil {
		_ = shell.Close()
		_ = client.Close()
		return nil, err
	}
	if err := shell.Shell(); err != nil {
		_ = shell.Close()
		_ = client.Close()
		return nil, err
	}

	s := newSession(newID(), t, client, shell, stdin, cols, rows)
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.order = append(m.order, s.ID)
	m.mu.Unlock()

	go s.readLoop(stdout)
	go s.waitLoop()
	go m.keepalive(s)
	go m.statsLoop(s)
	go func() {
		<-s.Done()
		m.mu.Lock()
		delete(m.sessions, s.ID)
		for i, id := range m.order {
			if id == s.ID {
				m.order = append(m.order[:i], m.order[i+1:]...)
				break
			}
		}
		m.mu.Unlock()
	}()
	return s, nil
}

func (m *Manager) Get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

func (m *Manager) Info(s *Session) Info {
	return Info{
		ID:           s.ID,
		Name:         s.Target.Name,
		Host:         s.Target.Host,
		Port:         s.Target.Port,
		User:         s.Target.User,
		ConnectionID: s.Target.ConnID,
		Local:        s.Target.Local,
		CreatedAt:    s.CreatedAt,
		LastActiveAt: s.LastActive(),
		Attached:     s.Subscribers(),
		TTLSeconds:   int64(m.TTL().Seconds()),
	}
}

func (m *Manager) List() []Info {
	m.mu.Lock()
	ids := append([]string(nil), m.order...)
	m.mu.Unlock()
	out := make([]Info, 0, len(ids))
	for _, id := range ids {
		s := m.Get(id)
		if s == nil {
			continue
		}
		out = append(out, m.Info(s))
	}
	return out
}

func (m *Manager) Close(id string) bool {
	if s := m.Get(id); s != nil {
		s.Close()
		return true
	}
	return false
}

func (m *Manager) CloseAll() {
	m.mu.Lock()
	all := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	for _, s := range all {
		s.Close()
	}
}

// Reap closes sessions that have been idle longer than the configured TTL. The
// default is 24h so a terminal survives a laptop sleep or a browser restart.
func (m *Manager) Reap() {
	ttl := m.TTL()
	m.mu.Lock()
	all := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	now := time.Now()
	for _, s := range all {
		if now.Sub(s.LastActive()) > ttl {
			s.BroadcastText(map[string]any{"t": "expired", "ttl": int64(ttl.Seconds())})
			s.Close()
		}
	}
}

func (m *Manager) keepalive(s *Session) {
	for {
		sec := m.st.Settings().KeepaliveSec
		if sec < 10 {
			sec = 10
		}
		select {
		case <-s.Done():
			return
		case <-time.After(time.Duration(sec) * time.Second):
			if _, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				s.finish(-1)
				return
			}
		}
	}
}

func (m *Manager) statsLoop(s *Session) {
	ticker := time.NewTicker(2500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-s.Done():
			return
		case <-ticker.C:
		case <-s.statsKick:
		}
		if s.Subscribers() == 0 {
			continue
		}
		smp, err := s.Sample()
		if err != nil {
			continue
		}
		s.BroadcastText(map[string]any{"t": "stats", "data": smp})
	}
}

type TestResult struct {
	OK      bool   `json:"ok"`
	MS      int64  `json:"ms"`
	Banner  string `json:"banner,omitempty"`
	Message string `json:"message,omitempty"`
}

func Test(t Target) TestResult {
	start := time.Now()
	client, err := Dial(t)
	if err != nil {
		return TestResult{OK: false, MS: time.Since(start).Milliseconds(), Message: humanize(err)}
	}
	defer client.Close()
	return TestResult{
		OK:     true,
		MS:     time.Since(start).Milliseconds(),
		Banner: string(client.ServerVersion()),
	}
}

func humanize(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "unable to authenticate"):
		return "认证失败：用户名或密码/私钥不正确"
	case strings.Contains(msg, "no supported methods remain"):
		return "认证方式不被服务器接受"
	case strings.Contains(msg, "connection refused"):
		return "连接被拒绝：目标端口未开放或 SSH 服务未启动"
	case strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "connection timed out"):
		return "连接超时：请检查地址与网络"
	case strings.Contains(msg, "no such host"):
		return "域名解析失败"
	case strings.Contains(msg, "handshake failed"):
		return "SSH 握手失败：对方可能不是 SSH 服务"
	}
	return msg
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
