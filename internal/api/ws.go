package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  16 * 1024,
	WriteBufferSize: 16 * 1024,
	// The app may be embedded in the fnOS desktop (different port), so the
	// browser Origin will not match the API host. Authorisation is cookie based.
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	sess := s.mgr.Get(id)
	if sess == nil {
		writeErr(w, http.StatusNotFound, "会话不存在或已结束")
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	sub := sess.Attach()
	defer sess.Detach(sub)

	done := make(chan struct{})
	defer close(done)

	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case f, ok := <-sub.C:
				if !ok {
					_ = conn.WriteControl(websocket.CloseMessage,
						websocket.FormatCloseMessage(websocket.CloseNormalClosure, "session closed"),
						time.Now().Add(2*time.Second))
					_ = conn.Close()
					return
				}
				var err error
				if f.Reset {
					if err = conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"reset"}`)); err != nil {
						return
					}
				}
				if f.Binary != nil {
					err = conn.WriteMessage(websocket.BinaryMessage, f.Binary)
				} else {
					err = conn.WriteMessage(websocket.TextMessage, f.Text)
				}
				if err != nil {
					return
				}
			case <-ticker.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
					return
				}
			}
		}
	}()

	conn.SetReadLimit(8 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(150 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(150 * time.Second))
	})

	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(150 * time.Second))
		if mt == websocket.BinaryMessage {
			if err := sess.Write(data); err != nil {
				return
			}
			continue
		}
		var msg struct {
			T    string `json:"t"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
			Data string `json:"data"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.T {
		case "resize":
			sess.Resize(msg.Cols, msg.Rows)
		case "input":
			_ = sess.Write([]byte(msg.Data))
		case "ping":
			_ = conn.WriteControl(websocket.PongMessage, []byte("p"), time.Now().Add(2*time.Second))
		}
	}
}
