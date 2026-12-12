package api

import (
	"net/http"

	"github.com/Mr-losfer/nacre/internal/store"
)

type snippetIn struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Group   string `json:"group"`
	Note    string `json:"note"`
}

func (s *Server) handleSnippets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"snippets": s.st.Snippets()})
	case http.MethodPost:
		var in snippetIn
		if !decode(w, r, &in) {
			return
		}
		sp, err := s.st.UpsertSnippet(store.Snippet{
			ID:      in.ID,
			Name:    in.Name,
			Command: in.Command,
			Group:   in.Group,
			Note:    in.Note,
		})
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, sp)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
	}
}

func (s *Server) handleSnippet(w http.ResponseWriter, r *http.Request, id string) {
	switch r.Method {
	case http.MethodPut:
		var in snippetIn
		if !decode(w, r, &in) {
			return
		}
		in.ID = id
		sp, err := s.st.UpsertSnippet(store.Snippet{
			ID:      in.ID,
			Name:    in.Name,
			Command: in.Command,
			Group:   in.Group,
			Note:    in.Note,
		})
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, sp)
	case http.MethodDelete:
		if err := s.st.DeleteSnippet(id); err != nil {
			writeErr(w, http.StatusNotFound, "命令不存在")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
	}
}

func (s *Server) handleSnippetsReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	list, err := s.st.ResetSnippets()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "恢复失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snippets": list})
}
