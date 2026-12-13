package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr-losfer/nacre/internal/update"
)

// handleExport streams everything needed to rebuild this instance as a zip:
// the config, the credential key and custom backgrounds. SSH sessions are
// memory-only and are not included.
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	dir := s.st.Dir()
	name := fmt.Sprintf("ls-ssh-backup-%s.zip", time.Now().Format("20060102-1504"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")

	zw := zip.NewWriter(w)
	defer zw.Close()

	manifest := map[string]any{
		"app":        "ls-ssh",
		"version":    s.version,
		"exportedAt": time.Now().Format(time.RFC3339),
	}
	mb, _ := json.MarshalIndent(manifest, "", "  ")
	if err := addZipBytes(zw, "manifest.json", mb, 0o600); err != nil {
		return
	}
	for _, n := range []string{"ls-ssh.json", "secret.key"} {
		if err := addZipFile(zw, n, filepath.Join(dir, n)); err != nil {
			return
		}
	}
	bgDir := filepath.Join(dir, "bg")
	entries, _ := os.ReadDir(bgDir)
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if err := addZipFile(zw, path.Join("bg", e.Name()), filepath.Join(bgDir, e.Name())); err != nil {
			return
		}
	}
}

func addZipFile(zw *zip.Writer, name, src string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	mode := os.FileMode(0o600)
	if st, err := os.Stat(src); err == nil {
		mode = st.Mode().Perm()
	}
	return addZipBytes(zw, name, b, mode)
}

func addZipBytes(zw *zip.Writer, name string, b []byte, mode os.FileMode) error {
	h := &zip.FileHeader{Name: name, Method: zip.Deflate}
	h.SetMode(mode)
	h.Modified = time.Now()
	fw, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = fw.Write(b)
	return err
}

// handleImport replaces the data directory with an uploaded backup. The
// current session is invalidated because the password hash travels with it.
func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "读取上传内容失败")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "没有收到备份文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取备份失败")
		return
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "不是有效的 zip 备份")
		return
	}

	files := map[string][]byte{}
	var total int64
	for _, f := range zr.File {
		if len(files) >= 512 {
			writeErr(w, http.StatusBadRequest, "备份条目过多")
			return
		}
		n := path.Clean(f.Name)
		if strings.HasPrefix(n, "..") || strings.HasPrefix(n, "/") || strings.Contains(n, "..") {
			writeErr(w, http.StatusBadRequest, "备份内容包含非法路径")
			return
		}
		// Backups made before the rename carry nacre.json.
		if n == "nacre.json" {
			n = "ls-ssh.json"
		}
		switch {
		case n == "ls-ssh.json", n == "secret.key", n == "manifest.json",
			strings.HasPrefix(n, "bg/") && !strings.HasSuffix(n, "/"):
		default:
			continue
		}
		rc, err := f.Open()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "备份条目损坏")
			return
		}
		b, err := io.ReadAll(io.LimitReader(rc, 32<<20))
		rc.Close()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "备份条目损坏")
			return
		}
		total += int64(len(b))
		if total > 64<<20 {
			writeErr(w, http.StatusBadRequest, "备份解压后超过 64MB")
			return
		}
		files[n] = b
	}
	cfgRaw, ok := files["ls-ssh.json"]
	if !ok {
		writeErr(w, http.StatusBadRequest, "备份里缺少 ls-ssh.json")
		return
	}
	var probe map[string]any
	if err := json.Unmarshal(cfgRaw, &probe); err != nil {
		writeErr(w, http.StatusBadRequest, "ls-ssh.json 已损坏")
		return
	}

	dir := s.st.Dir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		writeErr(w, http.StatusInternalServerError, "数据目录不可写")
		return
	}
	// Keep one rolling copy of the previous config so a bad import is undoable
	// by hand.
	if old, err := os.ReadFile(filepath.Join(dir, "ls-ssh.json")); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "ls-ssh.json.bak"), old, 0o600)
	}
	for n, b := range files {
		if n == "manifest.json" {
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			writeErr(w, http.StatusInternalServerError, "写入失败")
			return
		}
		perm := os.FileMode(0o600)
		if strings.HasPrefix(n, "bg/") {
			perm = 0o644
		}
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, b, perm); err != nil {
			writeErr(w, http.StatusInternalServerError, "写入失败")
			return
		}
		if err := os.Rename(tmp, dst); err != nil {
			writeErr(w, http.StatusInternalServerError, "写入失败")
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"restart": true,
		"message": "导入完成，服务正在重启，请用备份中的密码重新登录",
	})
	go func() {
		time.Sleep(1500 * time.Millisecond)
		s.mgr.CloseAll()
		time.Sleep(200 * time.Millisecond)
		exe, err := os.Executable()
		if err != nil {
			return
		}
		_ = update.Exec(exe)
	}()
}
