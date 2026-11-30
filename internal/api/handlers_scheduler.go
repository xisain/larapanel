package api

import (
	"database/sql"
	"errors"
	"net/http"
)

func (s *Server) handleToggleScheduler(w http.ResponseWriter, r *http.Request) {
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
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	if err := s.cronSvc.SetEnabled(site.ID, req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "scheduler.toggle", "site", site.Slug, map[string]any{"enabled": req.Enabled})
	writeJSON(w, http.StatusOK, map[string]any{"scheduler_enabled": req.Enabled})
}

func (s *Server) handleSchedulerLog(w http.ResponseWriter, r *http.Request) {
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
	logText, err := s.cronSvc.TailLog(site.Slug, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"log": logText})
}
