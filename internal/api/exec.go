package api

import (
	"net/http"
	"strings"
	"time"
)

type execIn struct {
	Session string `json:"session"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// handleExec runs a one-off command on an existing session. Used by the AI
// tools and by any future automation; it does not touch the PTY.
func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	var in execIn
	if !decode(w, r, &in) {
		return
	}
	in.Command = strings.TrimSpace(in.Command)
	if in.Command == "" {
		writeErr(w, http.StatusBadRequest, "命令为空")
		return
	}
	if len(in.Command) > 8192 {
		writeErr(w, http.StatusBadRequest, "命令过长")
		return
	}
	sess := s.mgr.Get(in.Session)
	if sess == nil {
		writeErr(w, http.StatusNotFound, "会话不存在或已过期")
		return
	}
	timeout := time.Duration(in.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if timeout > 120*time.Second {
		timeout = 120 * time.Second
	}
	res, err := sess.Run(in.Command, timeout)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
