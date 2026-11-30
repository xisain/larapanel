package api

import (
	"net/http"
	"strings"
)

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	var team, aud string
	_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = 'cf_access_team'`).Scan(&team)
	_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = 'cf_access_aud'`).Scan(&aud)
	if team == "" {
		team = s.cfg.CFAccessTeam
	}
	if aud == "" {
		aud = s.cfg.CFAccessAUD
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": map[string]any{
			"cf_access_team": team,
			"cf_access_aud":  aud,
			"listen_addr":    s.cfg.ListenAddr,
			"caddy_admin":    s.cfg.CaddyAdminURL,
			"dev_mode":       s.cfg.DevMode,
		},
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CFAccessTeam string `json:"cf_access_team"`
		CFAccessAUD  string `json:"cf_access_aud"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	team := strings.TrimSpace(req.CFAccessTeam)
	aud := strings.TrimSpace(req.CFAccessAUD)

	for k, v := range map[string]string{"cf_access_team": team, "cf_access_aud": aud} {
		_, err := s.db.Exec(`
			INSERT INTO settings (key, value, is_encrypted) VALUES (?, ?, 0)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
		`, k, v)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.cfVerifier.Configure(team, aud)
	s.audit(r, "settings.update", "settings", "cf_access", map[string]any{"team": team})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSyncCaddy(w http.ResponseWriter, r *http.Request) {
	if err := s.SyncCaddyAll(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "caddy.sync", "caddy", "srv_tunnel", nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(`
		SELECT a.id, COALESCE(u.email, ''), a.action, a.target_type, a.target_id, a.metadata_json, a.ip_address, a.created_at
		FROM audit_logs a
		LEFT JOIN users u ON u.id = a.user_id
		ORDER BY a.id DESC
		LIMIT 100
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	type auditEntry struct {
		ID         int64  `json:"id"`
		UserEmail  string `json:"user_email"`
		Action     string `json:"action"`
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
		Metadata   string `json:"metadata_json"`
		IPAddress  string `json:"ip_address"`
		CreatedAt  string `json:"created_at"`
	}
	out := make([]auditEntry, 0)
	for rows.Next() {
		var e auditEntry
		if err := rows.Scan(&e.ID, &e.UserEmail, &e.Action, &e.TargetType, &e.TargetID, &e.Metadata, &e.IPAddress, &e.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": out})
}
