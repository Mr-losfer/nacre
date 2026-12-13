package config

import (
	"os"
	"strconv"
	"strings"
)

// Config holds process-level configuration resolved from environment.
type Config struct {
	Version   string
	Addr      string
	DataDir   string
	LocalHost string
	LocalPort int
	Mode      string // fnos | docker | bare
	PublicURL string
}

// env returns the first non-empty value among keys, falling back to def.
// LS_SSH_* is the current name; NACRE_* is still read so compose files and
// scripts written before the rename keep working.
func env(def string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return def
}

func Load(version string) Config {
	c := Config{
		Version:   version,
		Addr:      env("0.0.0.0:8420", "LS_SSH_ADDR", "NACRE_ADDR"),
		DataDir:   env("/data", "LS_SSH_DATA", "NACRE_DATA"),
		LocalHost: env("127.0.0.1", "LS_SSH_LOCAL_HOST", "NACRE_LOCAL_HOST"),
		LocalPort: 22,
		Mode:      env("bare", "LS_SSH_MODE", "NACRE_MODE"),
		PublicURL: env("", "LS_SSH_PUBLIC_URL", "NACRE_PUBLIC_URL"),
	}
	if p, err := strconv.Atoi(env("22", "LS_SSH_LOCAL_PORT", "NACRE_LOCAL_PORT")); err == nil && p > 0 {
		c.LocalPort = p
	}
	if strings.HasPrefix(c.Addr, ":") {
		c.Addr = "0.0.0.0" + c.Addr
	}
	return c
}

// Port returns the listening port as configured (used for display).
func (c Config) Port() string {
	if i := strings.LastIndex(c.Addr, ":"); i >= 0 {
		return c.Addr[i+1:]
	}
	return "8420"
}

// ProvisionPassword returns the one-shot password handed over by the installer.
// It is read once at boot and the file is removed, so the plaintext never stays
// on disk longer than necessary.
func (c Config) ProvisionPassword() (string, bool) {
	path := env("", "LS_SSH_PASSWORD_FILE", "NACRE_PASSWORD_FILE")
	if path == "" {
		return "", false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	_ = os.Remove(path)
	pw := strings.TrimSpace(string(b))
	if len(pw) < 4 {
		return "", false
	}
	return pw, true
}
