package api

import (
	"database/sql"
	"errors"
	"net/http"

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
