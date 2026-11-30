package api

import (
	"net/http"

	"larapanel/internal/model"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleListPHPVersions(w http.ResponseWriter, r *http.Request) {
	versions, err := s.phpSvc.ListVersions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (s *Server) handleInstallPHPVersion(w http.ResponseWriter, r *http.Request) {
	version := chi.URLParam(r, "version")
	if err := model.ValidatePHPVersion(version); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.phpSvc.InstallVersion(r.Context(), version); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "php.install", "php", version, nil)
	versions, err := s.phpSvc.ListVersions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (s *Server) handleRestartPHPFPM(w http.ResponseWriter, r *http.Request) {
	version := chi.URLParam(r, "version")
	if err := model.ValidatePHPVersion(version); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.phpSvc.RestartFPM(r.Context(), version); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "php.restart", "php", version, nil)
	versions, err := s.phpSvc.ListVersions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}
