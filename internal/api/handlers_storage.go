package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

func (s *Server) handleListStorage(w http.ResponseWriter, r *http.Request) {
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
	res, err := s.storageSvc.List(site.Slug, r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"storage": res})
}

func (s *Server) handlePreviewStorageFile(w http.ResponseWriter, r *http.Request) {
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
	prev, err := s.storageSvc.PreviewText(site.Slug, r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preview": prev})
}

func (s *Server) handleServeStorageFile(w http.ResponseWriter, r *http.Request) {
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
	absPath, _, err := s.storageSvc.ResolveSafePath(site.Slug, r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	filename := filepath.Base(absPath)
	if r.URL.Query().Get("inline") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", filename))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	}
	http.ServeFile(w, r, absPath)
}

func (s *Server) handleUploadStorageFile(w http.ResponseWriter, r *http.Request) {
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
	if err := r.ParseMultipartForm(26 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing file field")
		return
	}
	defer file.Close()

	relPath := r.FormValue("path")
	entry, err := s.storageSvc.SaveUpload(site.Slug, relPath, header.Filename, file)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "storage.upload", "site", site.Slug, map[string]any{"path": entry.Path, "size_bytes": entry.SizeBytes})
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

func (s *Server) handleMkdirStorage(w http.ResponseWriter, r *http.Request) {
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
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	created, err := s.storageSvc.Mkdir(site.Slug, req.Path, req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "storage.mkdir", "site", site.Slug, map[string]any{"path": created})
	writeJSON(w, http.StatusCreated, map[string]any{"path": created})
}

func (s *Server) handleDeleteStorage(w http.ResponseWriter, r *http.Request) {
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
	relPath := r.URL.Query().Get("path")
	if err := s.storageSvc.Delete(site.Slug, relPath); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "storage.delete", "site", site.Slug, map[string]any{"path": relPath})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
