package store

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var ErrNotFound = errors.New("not found")

type Secret struct {
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"privateKey,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// Connection is a saved server profile. Secret stays encrypted on disk.
type Connection struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Host       string    `json:"host"`
	Port       int       `json:"port"`
	User       string    `json:"user"`
	Auth       string    `json:"auth"` // password | key
	Color      string    `json:"color,omitempty"`
	Note       string    `json:"note,omitempty"`
	Secret     string    `json:"secret,omitempty"`
	HasSecret  bool      `json:"hasSecret,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

type Settings struct {
	SessionTTLHours float64 `json:"sessionTTLHours"`
	KeepaliveSec    int     `json:"keepaliveSec"`
	Theme           string  `json:"theme"`
	FontSize        int     `json:"fontSize"`
	FontFamily      string  `json:"fontFamily"`
	CursorStyle     string  `json:"cursorStyle"`
	CursorBlink     bool    `json:"cursorBlink"`
	Scrollback      int     `json:"scrollback"`

	TerminalOpacity float64 `json:"terminalOpacity"`
	TerminalBlur    int     `json:"terminalBlur"`
	Background      string  `json:"background"` // "" | preset:<id> | image:<file>
	BackgroundDim   float64 `json:"backgroundDim"`
	BackgroundBlur  int     `json:"backgroundBlur"`
	PanelOpen       bool    `json:"panelOpen"`
	CopyOnSelect    bool    `json:"copyOnSelect"`
	RightClickPaste bool    `json:"rightClickPaste"`

	// Terminal extras
	MonoFont string `json:"monoFont"`
}

func defaultSettings() Settings {
	return Settings{
		SessionTTLHours: 24,
		KeepaliveSec:    30,
		Theme:           "graphite",
		FontSize:        13,
		FontFamily:      "sans",
		CursorStyle:     "bar",
		CursorBlink:     true,
		Scrollback:      5000,
		TerminalOpacity: 0.86,
		TerminalBlur:    0,
		Background:      "",
		BackgroundDim:   0.6,
		BackgroundBlur:  16,
		PanelOpen:       true,
		CopyOnSelect:    false,
		RightClickPaste: true,
		MonoFont:        "mono",
	}
}

type data struct {
	Version      int           `json:"version"`
	PasswordHash string        `json:"passwordHash,omitempty"`
	Epoch        int64         `json:"epoch"`
	Connections  []*Connection `json:"connections"`
	Settings     Settings      `json:"settings"`
}

type Store struct {
	mu   sync.RWMutex
	dir  string
	path string
	d    data
	key  *cipherKey
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "bg"), 0o750); err != nil {
		return nil, err
	}
	key, err := loadCipherKey(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, path: filepath.Join(dir, "nacre.json"), key: key}
	s.d = data{Version: 1, Settings: defaultSettings()}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(b, &s.d); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.d.Connections == nil {
		s.d.Connections = []*Connection{}
	}
	if s.d.Settings.SessionTTLHours <= 0 {
		s.d.Settings.SessionTTLHours = 24
	}
	if s.d.Settings.KeepaliveSec <= 0 {
		s.d.Settings.KeepaliveSec = 30
	}
	if s.d.Settings.Scrollback <= 0 {
		s.d.Settings.Scrollback = 5000
	}
	return s, nil
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(&s.d, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

// ---------- auth ----------

func (s *Store) HasPassword() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.d.PasswordHash != ""
}

func (s *Store) SetPassword(pw string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), 12)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.PasswordHash = string(hash)
	s.d.Epoch = time.Now().UnixNano()
	return s.saveLocked()
}

func (s *Store) CheckPassword(pw string) bool {
	s.mu.RLock()
	hash := s.d.PasswordHash
	s.mu.RUnlock()
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

func (s *Store) Epoch() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.d.Epoch
}

// ---------- connections ----------

func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

func (s *Store) ListConnections() []*Connection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Connection, len(s.d.Connections))
	for i, c := range s.d.Connections {
		cp := *c
		cp.HasSecret = c.Secret != ""
		cp.Secret = ""
		out[i] = &cp
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastUsedAt.Equal(out[j].LastUsedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].LastUsedAt.After(out[j].LastUsedAt)
	})
	return out
}

func (s *Store) GetConnection(id string) (*Connection, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.d.Connections {
		if c.ID == id {
			cp := *c
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (s *Store) UpsertConnection(c *Connection, sec Secret) (*Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if c.Port == 0 {
		c.Port = 22
	}
	if c.Auth == "" {
		c.Auth = "password"
	}
	if c.ID == "" {
		c.ID = newID()
		c.CreatedAt = now
	}
	// Only re-encrypt when a secret was supplied; otherwise keep existing blob.
	if sec.Password != "" || sec.PrivateKey != "" || sec.Passphrase != "" {
		payload, _ := json.Marshal(sec)
		enc, err := s.key.seal(payload)
		if err != nil {
			return nil, err
		}
		c.Secret = enc
	}
	found := false
	for i, ex := range s.d.Connections {
		if ex.ID == c.ID {
			if c.Secret == "" {
				c.Secret = ex.Secret
			}
			if c.CreatedAt.IsZero() {
				c.CreatedAt = ex.CreatedAt
			}
			c.LastUsedAt = ex.LastUsedAt
			s.d.Connections[i] = c
			found = true
			break
		}
	}
	if !found {
		s.d.Connections = append(s.d.Connections, c)
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	out := *c
	out.HasSecret = c.Secret != ""
	out.Secret = ""
	return &out, nil
}

func (s *Store) DeleteConnection(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.d.Connections[:0]
	found := false
	for _, c := range s.d.Connections {
		if c.ID == id {
			found = true
			continue
		}
		next = append(next, c)
	}
	if !found {
		return ErrNotFound
	}
	s.d.Connections = next
	return s.saveLocked()
}

func (s *Store) TouchConnection(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.d.Connections {
		if c.ID == id {
			c.LastUsedAt = time.Now()
			_ = s.saveLocked()
			return
		}
	}
}

// SecretFor decrypts the stored credential for a connection.
func (s *Store) SecretFor(c *Connection) Secret {
	if c == nil || c.Secret == "" {
		return Secret{}
	}
	raw, err := s.key.open(c.Secret)
	if err != nil {
		return Secret{}
	}
	var sec Secret
	_ = json.Unmarshal(raw, &sec)
	return sec
}

// ---------- settings ----------

func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.d.Settings
}

func (s *Store) SetSettings(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.SessionTTLHours <= 0 {
		v.SessionTTLHours = 24
	}
	if v.KeepaliveSec <= 0 {
		v.KeepaliveSec = 30
	}
	if v.Scrollback <= 0 {
		v.Scrollback = 5000
	}
	s.d.Settings = v
	return s.saveLocked()
}
