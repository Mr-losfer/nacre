// Package update checks GitHub releases and stages new binaries for an
// in-place restart. Containers cannot replace their own image, so the
// downloaded binary is kept under the data volume and exec'd on boot.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	Repo    = "Mr-losfer/nacre"
	apiBase = "https://api.github.com"
)

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

type Release struct {
	Version     string  `json:"version"`
	Notes       string  `json:"notes"`
	URL         string  `json:"url"`
	PublishedAt string  `json:"publishedAt"`
	Assets      []Asset `json:"assets"`
}

type Checker struct {
	Client *http.Client
	Repo   string
}

func New() *Checker {
	return &Checker{
		Client: &http.Client{Timeout: 20 * time.Second},
		Repo:   Repo,
	}
}

type releaseJSON struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

// Latest returns the newest published, non-prerelease release.
func (c *Checker) Latest(ctx context.Context) (*Release, error) {
	u := fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, c.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ls-ssh-updater")
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("仓库还没有发布版本")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
	}
	var r releaseJSON
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return nil, err
	}
	if r.Draft || r.Prerelease {
		return nil, errors.New("最新版本是预发布，已跳过")
	}
	out := &Release{
		Version:     strings.TrimPrefix(r.TagName, "v"),
		Notes:       r.Body,
		URL:         r.HTMLURL,
		PublishedAt: r.PublishedAt.Format(time.RFC3339),
	}
	for _, a := range r.Assets {
		out.Assets = append(out.Assets, Asset{Name: a.Name, URL: a.BrowserDownloadURL, Size: a.Size})
	}
	return out, nil
}

// AssetFor returns the release asset matching the running platform. Releases
// published before the rename only carry nacre-linux-* names, so those are
// accepted as a fallback.
func AssetFor(r *Release) *Asset {
	want := BinaryName()
	legacy := strings.Replace(want, "ls-ssh-", "nacre-", 1)
	for _, name := range []string{want, legacy} {
		for i := range r.Assets {
			if r.Assets[i].Name == name {
				return &r.Assets[i]
			}
		}
	}
	return nil
}

func BinaryName() string {
	switch runtime.GOARCH {
	case "arm64":
		return "ls-ssh-linux-arm64"
	case "arm":
		return "ls-ssh-linux-arm"
	case "386":
		return "ls-ssh-linux-386"
	default:
		return "ls-ssh-linux-amd64"
	}
}

// ParseVersion splits a tag into major/minor/patch.
func ParseVersion(v string) [3]int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out [3]int
	for i, p := range strings.SplitN(v, ".", 3) {
		if i > 2 {
			break
		}
		n, _ := strconv.Atoi(strings.TrimSpace(p))
		out[i] = n
	}
	return out
}

// Compare returns 1 if a > b, -1 if a < b, 0 if equal.
func Compare(a, b string) int {
	pa, pb := ParseVersion(a), ParseVersion(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

// Stage downloads the release binary into <data>/bin and records its version.
// The caller is responsible for restarting afterwards.
func (c *Checker) Stage(ctx context.Context, dataDir string, r *Release) (string, error) {
	asset := AssetFor(r)
	if asset == nil {
		return "", fmt.Errorf("这个版本没有提供 %s 的二进制", BinaryName())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ls-ssh-updater")
	resp, err := c.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}

	sum, err := c.fetchChecksum(ctx, r, asset.Name)
	if err != nil {
		return "", err
	}

	dir := filepath.Join(dataDir, "bin")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".ls-ssh-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	hasher := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(resp.Body, 128<<20))
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		os.Remove(tmpName)
		return "", errors.Join(copyErr, syncErr, closeErr)
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	if got != sum {
		os.Remove(tmpName)
		return "", fmt.Errorf("校验不一致：期望 %s… 实际 %s…", sum[:12], got[:12])
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	dst := filepath.Join(dir, "ls-ssh")
	if err := os.Rename(tmpName, dst); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "ls-ssh.version"), []byte(r.Version+"\n"), 0o600); err != nil {
		return "", err
	}
	return dst, nil
}

func (c *Checker) fetchChecksum(ctx context.Context, r *Release, name string) (string, error) {
	var url string
	for _, a := range r.Assets {
		if a.Name == "checksums.txt" {
			url = a.URL
			break
		}
	}
	if url == "" {
		return "", errors.New("发布里缺少 checksums.txt，无法校验下载内容")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("校验文件下载失败：HTTP %d", resp.StatusCode)
	}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && fields[1] == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt 里没有 %s", name)
}

// Staged returns a previously downloaded binary when it is newer than current.
// A build from before the rename may have staged it as bin/nacre; that file is
// adopted once under the new name.
func Staged(dataDir, current string) (string, string, bool) {
	dir := filepath.Join(dataDir, "bin")
	type candidate struct{ bin, ver string }
	for _, c := range []candidate{{"ls-ssh", "ls-ssh.version"}, {"nacre", "nacre.version"}} {
		p := filepath.Join(dir, c.bin)
		raw, err := os.ReadFile(filepath.Join(dir, c.ver))
		if err != nil {
			continue
		}
		v := strings.TrimSpace(string(raw))
		if v == "" || Compare(v, current) <= 0 {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
			continue
		}
		if c.bin != "ls-ssh" {
			np := filepath.Join(dir, "ls-ssh")
			if os.Rename(p, np) == nil {
				_ = os.WriteFile(filepath.Join(dir, "ls-ssh.version"), []byte(v+"\n"), 0o600)
				p = np
			}
		}
		return p, v, true
	}
	return "", "", false
}

// Verify runs `binary --version` and checks the reported version. This keeps
// a truncated or wrong-architecture download from bricking the container.
func Verify(path, want string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return err
	}
	got := strings.TrimSpace(string(out))
	got = strings.TrimPrefix(got, "ls-ssh ")
	if Compare(got, want) != 0 {
		return fmt.Errorf("自检版本不符：%s", got)
	}
	return nil
}

// Exec replaces the current process with the staged binary.
func Exec(path string) error {
	return syscall.Exec(path, []string{path}, os.Environ())
}
