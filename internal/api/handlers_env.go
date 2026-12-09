package api

import (
	"database/sql"
	"errors"
	"net/http"

	"larapanel/internal/services"
)

func (s *Server) handleGetEnv(w http.ResponseWriter, r *http.Request) {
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

	envState, err := s.envSvc.Get(site.ID, site.Slug)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"env": envState})
}

func (s *Server) handleUpdateEnv(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	var uidPtr *int64
	if u := currentUser(r); u != nil {
		uidPtr = &u.ID
	}
	envState, err := s.envSvc.Save(site.ID, site.Slug, req.Content, uidPtr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "env.update", "site", site.Slug, map[string]any{"version": envState.Version})
	writeJSON(w, http.StatusOK, map[string]any{"env": envState})
}

func (s *Server) handleListEnvRevisions(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	revs, err := s.envSvc.ListRevisions(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": revs})
}

func (s *Server) handleRestoreEnvRevision(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	revID, err := parseIDParam(r, "revId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid revision id")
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

	var uidPtr *int64
	if u := currentUser(r); u != nil {
		uidPtr = &u.ID
	}
	envState, err := s.envSvc.RestoreRevision(site.ID, site.Slug, revID, uidPtr)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "env.restore", "site", site.Slug, map[string]any{"revision_id": revID, "version": envState.Version})
	writeJSON(w, http.StatusOK, map[string]any{"env": envState})
}

func (s *Server) handleRunArtisan(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		Action  string `json:"action"`
		Command string `json:"command"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	var (
		res       *services.ArtisanResult
		auditName string
		auditMeta map[string]any
	)
	if req.Command != "" && req.Action == "" {
		res, err = s.artisan.RunCustom(r.Context(), site.Slug, site.PHPVersion, req.Command)
		auditName = "artisan.shell"
		auditMeta = map[string]any{"command": req.Command}
	} else {
		res, err = s.artisan.Run(r.Context(), site.Slug, site.PHPVersion, req.Action)
		auditName = "artisan." + req.Action
		auditMeta = map[string]any{}
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if res.MaintenanceMode != nil && res.ExitCode == 0 {
		m := 0
		if *res.MaintenanceMode {
			m = 1
		}
		_, _ = s.db.Exec(
			`UPDATE sites SET maintenance_mode = ?, maintenance_secret = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			m, res.MaintenanceSecret, site.ID,
		)
	}
	auditMeta["exit_code"] = res.ExitCode
	s.audit(r, auditName, "site", site.Slug, auditMeta)
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}
