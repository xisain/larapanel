package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"larapanel/internal/model"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleListWorkers(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	workers, err := s.supSvc.ListBySite(r.Context(), site.ID, site.Slug)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workers": workers})
}

func (s *Server) handleSaveWorker(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(siteID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req model.QueueWorker
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	req.SiteID = site.ID
	if widStr := chi.URLParam(r, "workerId"); widStr != "" {
		wid, err := parseIDParam(r, "workerId")
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid worker id")
			return
		}
		req.ID = wid
		// Keep existing name on update if omitted.
		if req.Name == "" {
			_ = s.db.QueryRow(`SELECT name FROM queue_workers WHERE id=? AND site_id=?`, wid, site.ID).Scan(&req.Name)
		}
	}

	worker, err := s.supSvc.Save(r.Context(), site.Slug, site.PHPVersion, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "worker.save", "worker", worker.Name, map[string]any{"site": site.Slug})
	writeJSON(w, http.StatusOK, map[string]any{"worker": worker})
}

func (s *Server) handleDeleteWorker(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	workerID, err := parseIDParam(r, "workerId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid worker id")
		return
	}
	site, err := s.fetchSiteByID(siteID)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err := s.supSvc.Delete(r.Context(), site.ID, site.Slug, workerID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "worker.delete", "site", site.Slug, map[string]any{"worker_id": workerID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleControlWorker(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	workerID, err := parseIDParam(r, "workerId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid worker id")
		return
	}
	action := chi.URLParam(r, "action")
	site, err := s.fetchSiteByID(siteID)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err := s.supSvc.Control(r.Context(), site.ID, site.Slug, workerID, action); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "worker."+action, "site", site.Slug, map[string]any{"worker_id": workerID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWorkerLog(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	workerID, err := parseIDParam(r, "workerId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid worker id")
		return
	}
	site, err := s.fetchSiteByID(siteID)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var name string
	if err := s.db.QueryRow(`SELECT name FROM queue_workers WHERE id=? AND site_id=?`, workerID, site.ID).Scan(&name); err != nil {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	logText, err := s.supSvc.TailLog(site.Slug, name, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"log": logText})
}

func defaultNightwatchPort(siteID int64) int {
	return 2406 + int(siteID)
}

func (s *Server) handleGetNightwatch(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(siteID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	port := site.NightwatchPort
	if port < 1024 || port > 65535 {
		port = defaultNightwatchPort(site.ID)
	}
	hasToken := false
	if envState, eerr := s.envSvc.Get(site.ID, site.Slug); eerr == nil {
		for _, line := range strings.Split(envState.Content, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "NIGHTWATCH_TOKEN=") && len(strings.TrimPrefix(t, "NIGHTWATCH_TOKEN=")) > 0 {
				hasToken = true
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nightwatch": map[string]any{
			"enabled":        site.NightwatchEnabled,
			"port":           port,
			"ingest_uri":     fmt.Sprintf("127.0.0.1:%d", port),
			"runtime_status": s.supSvc.NightwatchStatus(r.Context(), site.Slug, site.NightwatchEnabled),
			"has_token":      hasToken,
		},
	})
}

func (s *Server) handleConfigureNightwatch(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(siteID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req struct {
		Enabled   bool   `json:"enabled"`
		Port      int    `json:"port"`
		Token     string `json:"token"`
		InjectEnv *bool  `json:"inject_env"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	port := req.Port
	if port == 0 {
		if site.NightwatchPort >= 1024 && site.NightwatchPort <= 65535 {
			port = site.NightwatchPort
		} else {
			port = defaultNightwatchPort(site.ID)
		}
	}
	if req.Enabled && (port < 1024 || port > 65535) {
		writeError(w, http.StatusBadRequest, "port must be between 1024 and 65535")
		return
	}
	if req.Enabled {
		var conflict int
		_ = s.db.QueryRow(
			`SELECT COUNT(*) FROM sites WHERE nightwatch_enabled = 1 AND nightwatch_port = ? AND id <> ?`,
			port, site.ID,
		).Scan(&conflict)
		if conflict > 0 {
			writeError(w, http.StatusConflict, fmt.Sprintf("port %d is already used by another site's Nightwatch agent", port))
			return
		}
	}

	if _, err := s.db.Exec(
		`UPDATE sites SET nightwatch_enabled = ?, nightwatch_port = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		boolToInt(req.Enabled), port, site.ID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	inject := true
	if req.InjectEnv != nil {
		inject = *req.InjectEnv
	}
	token := strings.TrimSpace(req.Token)
	if req.Enabled && (inject || token != "") {
		updates := map[string]string{
			"NIGHTWATCH_INGEST_URI": fmt.Sprintf("127.0.0.1:%d", port),
		}
		if token != "" {
			updates["NIGHTWATCH_TOKEN"] = token
		}
		var uidPtr *int64
		if u := currentUser(r); u != nil {
			uidPtr = &u.ID
		}
		_, _ = s.envSvc.InjectKeys(site.ID, site.Slug, updates, uidPtr)
	}

	if err := s.supSvc.ConfigureNightwatch(r.Context(), site.Slug, site.PHPVersion, req.Enabled, port); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.audit(r, "nightwatch.configure", "site", site.Slug, map[string]any{"enabled": req.Enabled, "port": port})
	writeJSON(w, http.StatusOK, map[string]any{
		"nightwatch": map[string]any{
			"enabled":        req.Enabled,
			"port":           port,
			"ingest_uri":     fmt.Sprintf("127.0.0.1:%d", port),
			"runtime_status": s.supSvc.NightwatchStatus(r.Context(), site.Slug, req.Enabled),
		},
	})
}

func (s *Server) handleControlNightwatch(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	action := chi.URLParam(r, "action")
	site, err := s.fetchSiteByID(siteID)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err := s.supSvc.ControlNightwatch(r.Context(), site.Slug, action); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "nightwatch."+action, "site", site.Slug, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleNightwatchLog(w http.ResponseWriter, r *http.Request) {
	siteID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(siteID)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	logText, err := s.supSvc.TailNightwatchLog(site.Slug, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"log": logText})
}
