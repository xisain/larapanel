package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"

	"github.com/go-chi/chi/v5"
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

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	backups, err := s.pgSvc.ListBackups(dbID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"backups": backups})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	info, err := s.pgSvc.CreateBackup(r.Context(), dbID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "db.backup.create", "database", info.Filename, map[string]any{"db_id": dbID, "size_bytes": info.SizeBytes})
	writeJSON(w, http.StatusCreated, map[string]any{"backup": info})
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	filename := chi.URLParam(r, "filename")
	p, err := s.pgSvc.BackupFilePath(dbID, filename)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "backup not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	http.ServeFile(w, r, p)
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	filename := chi.URLParam(r, "filename")
	if err := s.pgSvc.RestoreBackup(r.Context(), dbID, filename); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "db.backup.restore", "database", filename, map[string]any{"db_id": dbID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	filename := chi.URLParam(r, "filename")
	if err := s.pgSvc.DeleteBackup(dbID, filename); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "db.backup.delete", "database", filename, map[string]any{"db_id": dbID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListTables(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	tables, err := s.pgSvc.ListTables(r.Context(), dbID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": tables})
}

func (s *Server) handleBrowseTable(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	schema := chi.URLParam(r, "schema")
	table := chi.URLParam(r, "table")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	res, err := s.pgSvc.BrowseTable(r.Context(), dbID, schema, table, limit, offset)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}

func (s *Server) handleQueryDatabase(w http.ResponseWriter, r *http.Request) {
	dbID, err := parseIDParam(r, "dbId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid database id")
		return
	}
	var req struct {
		SQL      string `json:"sql"`
		ReadOnly *bool  `json:"read_only"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	readOnly := true
	if req.ReadOnly != nil {
		readOnly = *req.ReadOnly
	}

	res, err := s.pgSvc.RunQuery(r.Context(), dbID, req.SQL, readOnly)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "db.query", "database", strconv.FormatInt(dbID, 10), map[string]any{"read_only": readOnly, "rows": res.RowCount})
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}
