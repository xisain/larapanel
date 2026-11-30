package api

import (
	"database/sql"
	"errors"
	"net/http"
)

func (s *Server) handleListDatabases(w http.ResponseWriter, r *http.Request) {
	dbs, err := s.pgSvc.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats := s.pgSvc.Stats(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"databases": dbs,
		"stats":     stats,
	})
}

func (s *Server) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DBName      string   `json:"db_name"`
		DBUser      string   `json:"db_user"`
		Password    string   `json:"password"`
		SiteID      *int64   `json:"site_id"`
		InjectEnv   bool     `json:"inject_env"`
		Extensions  []string `json:"extensions"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	var targetSiteSlug string
	if req.SiteID != nil {
		site, err := s.fetchSiteByID(*req.SiteID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "target site not found")
			return
		}
		targetSiteSlug = site.Slug
	}

	rec, password, err := s.pgSvc.Create(r.Context(), req.DBName, req.DBUser, req.Password, req.SiteID, req.Extensions)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	envInjected := false
	if req.InjectEnv && req.SiteID != nil {
		var uidPtr *int64
		if u := currentUser(r); u != nil {
			uidPtr = &u.ID
		}
		if _, err := s.envSvc.InjectKeys(*req.SiteID, targetSiteSlug, s.pgSvc.EnvVars(rec.DBName, rec.DBUser, password), uidPtr); err == nil {
			envInjected = true
		}
	}

	s.audit(r, "db.create", "database", rec.DBName, map[string]any{"user": rec.DBUser, "env_injected": envInjected})
	writeJSON(w, http.StatusCreated, map[string]any{
		"database":     rec,
		"password":     password,
		"env_injected": envInjected,
	})
}

func (s *Server) handleDeleteDatabase(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	if err := s.pgSvc.Delete(r.Context(), dbID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "database not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "db.delete", "database", "", map[string]any{"id": dbID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleInjectDatabaseEnv(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	var req struct {
		SiteID *int64 `json:"site_id"`
	}
	_ = decodeJSON(r, &req)

	dbName, dbUser, pass, linkedSiteID, err := s.pgSvc.Credentials(dbID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	targetSiteID := linkedSiteID
	if req.SiteID != nil {
		targetSiteID = req.SiteID
	}
	if targetSiteID == nil {
		writeError(w, http.StatusBadRequest, "site_id is required")
		return
	}

	site, err := s.fetchSiteByID(*targetSiteID)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}

	var uidPtr *int64
	if u := currentUser(r); u != nil {
		uidPtr = &u.ID
	}
	envState, err := s.envSvc.InjectKeys(site.ID, site.Slug, s.pgSvc.EnvVars(dbName, dbUser, pass), uidPtr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "db.inject_env", "site", site.Slug, map[string]any{"db_name": dbName})
	writeJSON(w, http.StatusOK, map[string]any{"env": envState})
}
