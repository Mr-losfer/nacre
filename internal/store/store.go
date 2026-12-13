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

	// Renderer is "auto" | "webgl" | "dom".
	Renderer string `json:"renderer"`
}

// Snippet is a saved command. Builtin ones ship with the app and can be
// edited or deleted like any other; the flag only drives the default set.
type Snippet struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Group   string `json:"group,omitempty"`
	Note    string `json:"note,omitempty"`
	Builtin bool   `json:"builtin,omitempty"`
}

// AIConfig holds an OpenAI-compatible endpoint. KeyEnc never leaves the
// process; the API layer reports HasKey instead.
type AIConfig struct {
	Enabled     bool    `json:"enabled"`
	BaseURL     string  `json:"baseUrl"`
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	Permission  string  `json:"permission"` // full | readonly
	HasKey      bool    `json:"hasKey"`
	KeyEnc      string  `json:"keyEnc,omitempty"`
}

// UpdateState is both preference and last-check cache.
type UpdateState struct {
	AutoCheck bool   `json:"autoCheck"`
	Skipped   string `json:"skipped,omitempty"`
	Latest    string `json:"latest,omitempty"`
	Notes     string `json:"notes,omitempty"`
	URL       string `json:"url,omitempty"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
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
		Renderer:        "auto",
	}
}

func defaultSnippets() []Snippet {
	return []Snippet{
		{ID: "b-sysinfo", Name: "系统概况", Command: "uname -a && uptime", Group: "系统", Builtin: true},
		{ID: "b-disk", Name: "磁盘占用", Command: "df -hT -x tmpfs -x devtmpfs", Group: "系统", Builtin: true},
		{ID: "b-mem", Name: "内存占用", Command: "free -h", Group: "系统", Builtin: true},
		{ID: "b-topcpu", Name: "CPU 前 10", Command: "ps aux --sort=-%cpu | head -n 11", Group: "系统", Builtin: true},
		{ID: "b-bigdir", Name: "一级目录大小", Command: "du -xh --max-depth=1 / 2>/dev/null | sort -rh | head -n 15", Group: "系统", Builtin: true},

		{ID: "b-ports", Name: "监听端口", Command: "ss -tulnp", Group: "网络", Builtin: true},
		{ID: "b-estab", Name: "已建立连接", Command: "ss -tnp state established", Group: "网络", Builtin: true},
		{ID: "b-route", Name: "路由表", Command: "ip route", Group: "网络", Builtin: true},
		{ID: "b-pubip", Name: "公网 IP", Command: "curl -s --max-time 5 https://ipinfo.io/ip", Group: "网络", Builtin: true},

		{ID: "b-dps", Name: "容器列表", Command: "docker ps -a --format 'table {{.Names}}\\t{{.Image}}\\t{{.Status}}\\t{{.Ports}}'", Group: "Docker", Builtin: true},
		{ID: "b-dstats", Name: "容器资源", Command: "docker stats --no-stream", Group: "Docker", Builtin: true},
		{ID: "b-ddf", Name: "Docker 磁盘", Command: "docker system df", Group: "Docker", Builtin: true},

		{ID: "b-journal", Name: "系统日志 100 行", Command: "journalctl -n 100 --no-pager", Group: "日志", Builtin: true},
		{ID: "b-authlog", Name: "认证日志", Command: "tail -n 50 /var/log/auth.log 2>/dev/null || tail -n 50 /var/log/secure", Group: "日志", Builtin: true},

		{ID: "b-failed", Name: "异常服务", Command: "systemctl --failed --no-pager", Group: "维护", Builtin: true},
		{ID: "b-dropcache", Name: "释放页缓存", Command: "sync && echo 3 | sudo tee /proc/sys/vm/drop_caches", Group: "维护", Note: "需要 root，会清空文件缓存", Builtin: true},
	}
}

type data struct {
	Version      int           `json:"version"`
	PasswordHash string        `json:"passwordHash,omitempty"`
	Epoch        int64         `json:"epoch"`
	Connections  []*Connection `json:"connections"`
	Settings     Settings      `json:"settings"`

	Snippets     []Snippet   `json:"snippets,omitempty"`
	SnippetsInit bool        `json:"snippetsInit,omitempty"`
	AI           AIConfig    `json:"ai,omitempty"`
	Update       UpdateState `json:"update,omitempty"`
	UpdateInit   bool        `json:"updateInit,omitempty"`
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
	s := &Store{dir: dir, path: filepath.Join(dir, "ls-ssh.json"), key: key}
	// Installations from before the rename keep everything in nacre.json.
	// Move it over once so an in-place upgrade does not lose servers.
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
		legacy := filepath.Join(dir, "nacre.json")
		if _, err := os.Stat(legacy); err == nil {
			_ = os.Rename(legacy, s.path)
		}
	}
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
	if s.d.Settings.Renderer == "" {
		s.d.Settings.Renderer = "auto"
	}
	needSave := false
	if !s.d.SnippetsInit {
		s.d.Snippets = defaultSnippets()
		s.d.SnippetsInit = true
		needSave = true
	}
	if s.d.AI.BaseURL == "" {
		s.d.AI.BaseURL = "https://api.openai.com/v1"
		s.d.AI.Model = "gpt-4o-mini"
		s.d.AI.Temperature = 0.2
		s.d.AI.Permission = "readonly"
		needSave = true
	}
	if s.d.AI.Permission == "" {
		s.d.AI.Permission = "readonly"
	}
	if !s.d.UpdateInit {
		s.d.Update = UpdateState{AutoCheck: true}
		s.d.UpdateInit = true
		needSave = true
	}
	if needSave {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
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
	if v.Renderer != "webgl" && v.Renderer != "dom" {
		v.Renderer = "auto"
	}
	s.d.Settings = v
	return s.saveLocked()
}

// ---------- snippets ----------

func (s *Store) Snippets() []Snippet {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Snippet, len(s.d.Snippets))
	copy(out, s.d.Snippets)
	return out
}

func (s *Store) UpsertSnippet(sp Snippet) (*Snippet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(sp.Name) == "" {
		return nil, errors.New("名称不能为空")
	}
	if strings.TrimSpace(sp.Command) == "" {
		return nil, errors.New("命令不能为空")
	}
	if sp.ID == "" {
		sp.ID = newID()
		sp.Builtin = false
		s.d.Snippets = append(s.d.Snippets, sp)
	} else {
		found := false
		for i := range s.d.Snippets {
			if s.d.Snippets[i].ID == sp.ID {
				sp.Builtin = s.d.Snippets[i].Builtin
				s.d.Snippets[i] = sp
				found = true
				break
			}
		}
		if !found {
			return nil, ErrNotFound
		}
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	out := sp
	return &out, nil
}

func (s *Store) DeleteSnippet(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.d.Snippets[:0]
	found := false
	for _, sp := range s.d.Snippets {
		if sp.ID == id {
			found = true
			continue
		}
		next = append(next, sp)
	}
	if !found {
		return ErrNotFound
	}
	s.d.Snippets = next
	return s.saveLocked()
}

func (s *Store) ResetSnippets() ([]Snippet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Snippets = defaultSnippets()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	out := make([]Snippet, len(s.d.Snippets))
	copy(out, s.d.Snippets)
	return out, nil
}

// ---------- ai ----------

func (s *Store) AIConfig() AIConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.d.AI
	c.HasKey = c.KeyEnc != ""
	c.KeyEnc = ""
	return c
}

// SetAIConfig stores the endpoint. A key of "" keeps the existing one,
// "-" clears it.
func (s *Store) SetAIConfig(c AIConfig, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.KeyEnc = s.d.AI.KeyEnc
	switch key {
	case "":
		// keep
	case "-":
		c.KeyEnc = ""
	default:
		enc, err := s.key.seal([]byte(strings.TrimSpace(key)))
		if err != nil {
			return err
		}
		c.KeyEnc = enc
	}
	if c.Permission != "full" {
		c.Permission = "readonly"
	}
	if c.BaseURL == "" {
		c.BaseURL = "https://api.openai.com/v1"
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.Temperature <= 0 || c.Temperature > 2 {
		c.Temperature = 0.2
	}
	s.d.AI = c
	return s.saveLocked()
}

func (s *Store) AIKey() string {
	s.mu.RLock()
	enc := s.d.AI.KeyEnc
	s.mu.RUnlock()
	if enc == "" {
		return ""
	}
	raw, err := s.key.open(enc)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ---------- update ----------

func (s *Store) UpdateState() UpdateState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.d.Update
}

func (s *Store) SetUpdateState(u UpdateState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Update = u
	return s.saveLocked()
}
