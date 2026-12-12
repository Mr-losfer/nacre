package api

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Mr-losfer/nacre/internal/update"
)

type updateView struct {
	Version   string `json:"version"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Skipped   string `json:"skipped"`
	Notes     string `json:"notes"`
	URL       string `json:"url"`
	CheckedAt int64  `json:"checkedAt"`
	AutoCheck bool   `json:"autoCheck"`
	CanApply  bool   `json:"canApply"`
	Mode      string `json:"mode"`
}

func (s *Server) updateView() updateView {
	st := s.st.UpdateState()
	avail := st.Latest != "" && update.Compare(st.Latest, s.version) > 0
	return updateView{
		Version:   s.version,
		Latest:    st.Latest,
		Available: avail && st.Skipped != st.Latest,
		Skipped:   st.Skipped,
		Notes:     st.Notes,
		URL:       st.URL,
		CheckedAt: st.CheckedAt,
		AutoCheck: st.AutoCheck,
		CanApply:  s.cfg.Mode != "fnos",
		Mode:      s.cfg.Mode,
	}
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.updateView())
	case http.MethodPut:
		var in struct {
			AutoCheck bool `json:"autoCheck"`
		}
		if !decode(w, r, &in) {
			return
		}
		st := s.st.UpdateState()
		st.AutoCheck = in.AutoCheck
		if err := s.st.SetUpdateState(st); err != nil {
			writeErr(w, http.StatusInternalServerError, "保存失败")
			return
		}
		writeJSON(w, http.StatusOK, s.updateView())
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
	}
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	st := s.st.UpdateState()
	if st.CheckedAt > 0 && time.Since(time.Unix(st.CheckedAt, 0)) < 30*time.Second {
		writeJSON(w, http.StatusOK, s.updateView())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if _, err := s.CheckUpdate(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.updateView())
}

// CheckUpdate queries GitHub and caches the result on disk.
func (s *Server) CheckUpdate(ctx context.Context) (*update.Release, error) {
	rel, err := s.upd.Latest(ctx)
	if err != nil {
		return nil, err
	}
	st := s.st.UpdateState()
	st.Latest = rel.Version
	st.Notes = clip(rel.Notes, 6000)
	st.URL = rel.URL
	st.CheckedAt = time.Now().Unix()
	if err := s.st.SetUpdateState(st); err != nil {
		log.Printf("update state: %v", err)
	}
	return rel, nil
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	if s.cfg.Mode == "fnos" {
		writeErr(w, http.StatusBadRequest, "fnOS 版请通过应用中心升级")
		return
	}
	s.updMu.Lock()
	if s.updRunning {
		s.updMu.Unlock()
		writeErr(w, http.StatusConflict, "正在更新，请稍候")
		return
	}
	s.updRunning = true
	s.updMu.Unlock()
	defer func() {
		s.updMu.Lock()
		s.updRunning = false
		s.updMu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	rel, err := s.upd.Latest(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if update.Compare(rel.Version, s.version) <= 0 {
		writeErr(w, http.StatusBadRequest, "已经是最新版本")
		return
	}
	path, err := s.upd.Stage(ctx, s.st.Dir(), rel)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := update.Verify(path, rel.Version); err != nil {
		_ = os.Remove(path)
		writeErr(w, http.StatusBadGateway, "新版本自检未通过，已放弃更新："+err.Error())
		return
	}
	st := s.st.UpdateState()
	st.Latest = rel.Version
	st.Notes = clip(rel.Notes, 6000)
	st.URL = rel.URL
	st.CheckedAt = time.Now().Unix()
	_ = s.st.SetUpdateState(st)

	log.Printf("已下载 %s，准备重启进程", rel.Version)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": rel.Version,
		"restart": true,
		"message": "更新已就绪，正在重启服务",
	})
	go func() {
		time.Sleep(1500 * time.Millisecond)
		s.mgr.CloseAll()
		time.Sleep(200 * time.Millisecond)
		if err := update.Exec(path); err != nil {
			log.Printf("重启失败: %v", err)
		}
	}()
}

func (s *Server) handleUpdateSkip(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	var in struct {
		Version string `json:"version"`
	}
	if !decode(w, r, &in) {
		return
	}
	st := s.st.UpdateState()
	st.Skipped = strings.TrimSpace(in.Version)
	if err := s.st.SetUpdateState(st); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	writeJSON(w, http.StatusOK, s.updateView())
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
