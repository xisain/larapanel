package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
)

func (s *Server) handleListSiteLogs(w http.ResponseWriter, r *http.Request) {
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
	files, err := s.logSvc.ListFiles(site.Slug)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleGetSiteLogEntries(w http.ResponseWriter, r *http.Request) {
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

	q := r.URL.Query()
	file := q.Get("file")
	level := q.Get("level")
	search := q.Get("q")
	limit, _ := strconv.Atoi(q.Get("limit"))

	res, err := s.logSvc.ReadEntries(site.Slug, file, level, search, limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"log": res})
}

func (s *Server) handleDownloadSiteLog(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	filename := r.URL.Query().Get("file")
	if filename == "" {
		filename = "laravel.log"
	}
	p, err := s.logSvc.LogFilePath(site.Slug, filename)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := os.Stat(p); os.IsNotExist(err) {
		writeError(w, http.StatusNotFound, "log file not found")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", site.Slug+"-"+filename))
	http.ServeFile(w, r, p)
}

func (s *Server) handleClearSiteLog(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		File string `json:"file"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.File == "" {
		req.File = "laravel.log"
	}
	if err := s.logSvc.ClearLog(site.Slug, req.File); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "log.clear", "site", site.Slug, map[string]any{"file": req.File})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
