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

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func Load(version string) Config {
	c := Config{
		Version:   version,
		Addr:      env("NACRE_ADDR", "0.0.0.0:8420"),
		DataDir:   env("NACRE_DATA", "/data"),
		LocalHost: env("NACRE_LOCAL_HOST", "127.0.0.1"),
		LocalPort: 22,
		Mode:      env("NACRE_MODE", "bare"),
		PublicURL: env("NACRE_PUBLIC_URL", ""),
	}
	if p, err := strconv.Atoi(env("NACRE_LOCAL_PORT", "22")); err == nil && p > 0 {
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
	path := env("NACRE_PASSWORD_FILE", "")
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
