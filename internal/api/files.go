package api

import (
	"io"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Mr-losfer/nacre/internal/sshx"
	"github.com/pkg/sftp"
)

type fileEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	Mode  string `json:"mode"`
	Mtime int64  `json:"mtime"`
	Link  string `json:"link,omitempty"`
}

func (s *Server) openSFTP(w http.ResponseWriter, r *http.Request) (*sshx.Session, *sftp.Client, bool) {
	sid := r.URL.Query().Get("session")
	if sid == "" {
		if err := r.ParseForm(); err == nil {
			sid = r.FormValue("session")
		}
	}
	return s.sftpByID(w, sid)
}

func (s *Server) sftpByID(w http.ResponseWriter, sid string) (*sshx.Session, *sftp.Client, bool) {
	if sid == "" {
		writeErr(w, http.StatusBadRequest, "缺少会话标识")
		return nil, nil, false
	}
	sess := s.mgr.Get(sid)
	if sess == nil {
		writeErr(w, http.StatusNotFound, "会话已结束")
		return nil, nil, false
	}
	cli, err := sess.SFTP()
	if err != nil {
		writeErr(w, http.StatusBadGateway, "SFTP 不可用："+err.Error())
		return nil, nil, false
	}
	return sess, cli, true
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	s.handleFileList(w, r)
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	_, cli, ok := s.openSFTP(w, r)
	if !ok {
		return
	}
	home, err := cli.Getwd()
	if err != nil || home == "" {
		home = "/"
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		p = home
	}
	p = path.Clean(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	infos, err := cli.ReadDir(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法读取目录："+err.Error())
		return
	}
	entries := make([]fileEntry, 0, len(infos))
	for _, fi := range infos {
		full := path.Join(p, fi.Name())
		e := fileEntry{
			Name:  fi.Name(),
			Path:  full,
			Dir:   fi.IsDir(),
			Size:  fi.Size(),
			Mode:  fi.Mode().String(),
			Mtime: fi.ModTime().Unix(),
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if target, err := cli.ReadLink(full); err == nil {
				e.Link = target
				if st, err := cli.Stat(full); err == nil {
					e.Dir = st.IsDir()
				}
			}
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	roots := []string{home}
	for _, cand := range []string{"/", "/vol1", "/vol2", "/vol3", "/vol4"} {
		if _, err := cli.Stat(cand); err == nil {
			roots = append(roots, cand)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path": p, "home": home, "roots": roots, "entries": entries,
	})
}

func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	_, cli, ok := s.openSFTP(w, r)
	if !ok {
		return
	}
	p := path.Clean(r.URL.Query().Get("path"))
	f, err := cli.Open(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法打开文件："+err.Error())
		return
	}
	defer f.Close()
	const max = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	truncated := false
	if len(data) > max {
		data = data[:max]
		truncated = true
	}
	if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		writeErr(w, http.StatusUnsupportedMediaType, "二进制文件不支持在线编辑")
		return
	}
	st, _ := f.Stat()
	writeJSON(w, http.StatusOK, map[string]any{
		"content": string(data), "truncated": truncated, "size": st.Size(), "path": p,
	})
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Session string `json:"session"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !decode(w, r, &in) {
		return
	}
	_, cli, ok := s.sftpByID(w, firstNonEmpty(in.Session, r.URL.Query().Get("session")))
	if !ok {
		return
	}
	p := path.Clean(in.Path)
	if err := cli.MkdirAll(path.Dir(p)); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f, err := cli.Create(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法写入："+err.Error())
		return
	}
	if _, err := f.Write([]byte(in.Content)); err != nil {
		f.Close()
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := f.Close(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	_, cli, ok := s.openSFTP(w, r)
	if !ok {
		return
	}
	p := path.Clean(r.URL.Query().Get("path"))
	f, err := cli.Open(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法打开："+err.Error())
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusBadRequest, "不能下载目录")
		return
	}
	name := path.Base(p)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+urlEncode(name))
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, f)
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	sid := r.URL.Query().Get("session")
	_, cli, ok := s.sftpByID(w, sid)
	if !ok {
		return
	}
	dir := r.URL.Query().Get("path")
	if dir == "" {
		dir = "/"
	}
	dir = path.Clean(dir)

	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "上传格式不正确")
		return
	}
	saved := []string{}
	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}
		if part.FileName() == "" {
			part.Close()
			continue
		}
		name := path.Base(part.FileName())
		dest := path.Join(dir, name)
		f, err := cli.Create(dest)
		if err != nil {
			part.Close()
			writeErr(w, http.StatusBadRequest, "无法创建文件："+err.Error())
			return
		}
		n, err := io.Copy(f, part)
		f.Close()
		part.Close()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "上传中断："+err.Error())
			return
		}
		saved = append(saved, dest)
		_ = n
	}
	if len(saved) == 0 {
		writeErr(w, http.StatusBadRequest, "没有收到文件")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "files": saved})
}

func (s *Server) handleFileMkdir(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Session string `json:"session"`
		Path    string `json:"path"`
	}
	if !decode(w, r, &in) {
		return
	}
	_, cli, ok := s.sftpByID(w, firstNonEmpty(in.Session, r.URL.Query().Get("session")))
	if !ok {
		return
	}
	if err := cli.MkdirAll(path.Clean(in.Path)); err != nil {
		writeErr(w, http.StatusBadRequest, "创建失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Session string `json:"session"`
		From    string `json:"from"`
		To      string `json:"to"`
	}
	if !decode(w, r, &in) {
		return
	}
	_, cli, ok := s.sftpByID(w, firstNonEmpty(in.Session, r.URL.Query().Get("session")))
	if !ok {
		return
	}
	if err := cli.Rename(path.Clean(in.From), path.Clean(in.To)); err != nil {
		if err2 := cli.PosixRename(path.Clean(in.From), path.Clean(in.To)); err2 != nil {
			writeErr(w, http.StatusBadRequest, "重命名失败："+err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Session string   `json:"session"`
		Paths   []string `json:"paths"`
	}
	if !decode(w, r, &in) {
		return
	}
	_, cli, ok := s.sftpByID(w, firstNonEmpty(in.Session, r.URL.Query().Get("session")))
	if !ok {
		return
	}
	if len(in.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, "未选择文件")
		return
	}
	for _, p := range in.Paths {
		clean := path.Clean(p)
		if clean == "/" || clean == "." {
			writeErr(w, http.StatusBadRequest, "不能删除根目录")
			return
		}
		if err := cli.RemoveAll(clean); err != nil {
			writeErr(w, http.StatusBadRequest, "删除失败："+err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func urlEncode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(hex2(c)))
		}
	}
	return b.String()
}

func hex2(c byte) string {
	const hex = "0123456789abcdef"
	return string([]byte{hex[c>>4], hex[c&0xf]})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
