package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

const CookieName = "ls-ssh_sid"

// Manager issues stateless, HMAC-signed session cookies. Keeping them stateless
// means a container restart does not log the user out, while changing the access
// password (which bumps the store epoch) invalidates every outstanding cookie.
type Manager struct {
	key   []byte
	ttl   time.Duration
	epoch func() int64
}

func New(key []byte, epoch func() int64, ttl time.Duration) *Manager {
	return &Manager{key: key, ttl: ttl, epoch: epoch}
}

func (m *Manager) Issue() (string, time.Time) {
	exp := time.Now().Add(m.ttl)
	payload := "v1." + strconv.FormatInt(exp.Unix(), 10) + "." + strconv.FormatInt(m.epoch(), 10)
	return payload + "." + m.sign(payload), exp
}

func (m *Manager) Verify(tok string) bool {
	parts := strings.Split(tok, ".")
	if len(parts) != 4 || parts[0] != "v1" {
		return false
	}
	payload := strings.Join(parts[:3], ".")
	if !hmac.Equal([]byte(parts[3]), []byte(m.sign(payload))) {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	e, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || e != m.epoch() {
		return false
	}
	return true
}

func (m *Manager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (m *Manager) TTL() time.Duration { return m.ttl }

// RandomToken is used for one-off values such as upload nonces.
func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
