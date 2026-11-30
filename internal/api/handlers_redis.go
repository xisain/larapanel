package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleRedisStats(w http.ResponseWriter, r *http.Request) {
	stats := s.redisSvc.Stats(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"stats": stats})
}

func (s *Server) handleRedisFlush(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(chi.URLParam(r, "dbIndex"))
	if err != nil || idx < 0 || idx > 15 {
		writeError(w, http.StatusBadRequest, "invalid redis db index (0-15)")
		return
	}
	if err := s.redisSvc.FlushDB(r.Context(), idx); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "redis.flush", "redis", strconv.Itoa(idx), nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleInjectRedisEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SiteID  int64 `json:"site_id"`
		DBIndex *int  `json:"db_index"`
	}
	if err := decodeJSON(r, &req); err != nil || req.SiteID <= 0 {
		writeError(w, http.StatusBadRequest, "valid site_id is required")
		return
	}
	site, err := s.fetchSiteByID(req.SiteID)
	if err != nil {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	dbIdx := site.RedisDBIndex
	if req.DBIndex != nil {
		if *req.DBIndex < 0 || *req.DBIndex > 15 {
			writeError(w, http.StatusBadRequest, "db_index must be 0-15")
			return
		}
		dbIdx = *req.DBIndex
		_, _ = s.db.Exec(`UPDATE sites SET redis_db_index = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, dbIdx, site.ID)
	}

	var uidPtr *int64
	if u := currentUser(r); u != nil {
		uidPtr = &u.ID
	}
	envState, err := s.envSvc.InjectKeys(site.ID, site.Slug, s.redisSvc.EnvVars(dbIdx), uidPtr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "redis.inject_env", "site", site.Slug, map[string]any{"db_index": dbIdx})
	writeJSON(w, http.StatusOK, map[string]any{"env": envState})
}
