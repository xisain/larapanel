package api

import (
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func (s *Server) handleMonitorSnapshot(w http.ResponseWriter, r *http.Request) {
	snap := s.monitor.Collect(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"snapshot": snap})
}

func (s *Server) handleWSMonitor(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	if err := wsjson.Write(r.Context(), conn, s.monitor.Collect(r.Context())); err != nil {
		return
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if err := wsjson.Write(r.Context(), conn, s.monitor.Collect(r.Context())); err != nil {
				return
			}
		}
	}
}
