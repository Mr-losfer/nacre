package api

import (
	"io"
	"net/http"
	"strings"

	"github.com/Mr-losfer/nacre/internal/ai"
	"github.com/Mr-losfer/nacre/internal/store"
)

type aiConfigIn struct {
	Enabled     bool    `json:"enabled"`
	BaseURL     string  `json:"baseUrl"`
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	Permission  string  `json:"permission"`
	Key         string  `json:"key"`
}

func (s *Server) handleAIConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := s.st.AIConfig()
		writeJSON(w, http.StatusOK, cfg)
	case http.MethodPut:
		var in aiConfigIn
		if !decode(w, r, &in) {
			return
		}
		if in.Permission != "full" && in.Permission != "readonly" {
			in.Permission = "readonly"
		}
		if !strings.HasPrefix(in.BaseURL, "http://") && !strings.HasPrefix(in.BaseURL, "https://") {
			writeErr(w, http.StatusBadRequest, "接口地址需要以 http:// 或 https:// 开头")
			return
		}
		cfg := store.AIConfig{
			Enabled:     in.Enabled,
			BaseURL:     in.BaseURL,
			Model:       in.Model,
			Temperature: in.Temperature,
			Permission:  in.Permission,
		}
		if err := s.st.SetAIConfig(cfg, in.Key); err != nil {
			writeErr(w, http.StatusInternalServerError, "保存失败")
			return
		}
		writeJSON(w, http.StatusOK, s.st.AIConfig())
	default:
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
	}
}

// handleAIChat proxies a streaming chat completion. The browser never sees
// the API key.
func (s *Server) handleAIChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "方法不支持")
		return
	}
	cfg := s.st.AIConfig()
	if !cfg.Enabled {
		writeErr(w, http.StatusBadRequest, "AI 功能未启用，请到设置里开启")
		return
	}
	key := s.st.AIKey()
	if key == "" {
		writeErr(w, http.StatusBadRequest, "还没有填写 API Key")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取请求失败")
		return
	}
	client := ai.New(cfg.BaseURL, key, cfg.Model, cfg.Temperature)
	resp, err := client.Chat(r.Context(), body)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 16*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if readErr != nil {
			return
		}
	}
}
