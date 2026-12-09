package api

import (
	"database/sql"
	"errors"
	"net/http"

	"larapanel/internal/services"
)

// MobileSiteSummary provides a compact per-site health overview for Flutter/mobile clients.
type MobileSiteSummary struct {
	ID               int64              `json:"id"`
	Name             string             `json:"name"`
	Slug             string             `json:"slug"`
	Domain           string             `json:"domain"`
	PHPVersion       string             `json:"php_version"`
	Status           string             `json:"status"`
	CurrentRelease   string             `json:"current_release"`
	MaintenanceMode  bool               `json:"maintenance_mode"`
	SchedulerEnabled bool               `json:"scheduler_enabled"`
	ErrorCount       int                `json:"error_count"`
	WarningCount     int                `json:"warning_count"`
	LatestError      *services.LogEntry `json:"latest_error,omitempty"`
	WorkersTotal     int                `json:"workers_total"`
	WorkersRunning   int                `json:"workers_running"`
}

func (s *Server) handleListAPITokens(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	tokens, err := s.authSvc.ListAPITokens(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleCreateAPIToken(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	tok, plain, err := s.authSvc.CreateAPIToken(u.ID, req.Name, req.Scope)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "token.create", "api_token", tok.Name, map[string]any{"scope": tok.Scope})
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":       tok,
		"plain_token": plain,
	})
}

func (s *Server) handleDeleteAPIToken(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	tokenID, err := parseIDParam(r, "tokenId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid token id")
		return
	}
	if err := s.authSvc.DeleteAPIToken(u.ID, tokenID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "token not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "token.revoke", "api_token", "", map[string]any{"id": tokenID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleMobileOverview returns a single aggregated payload for Flutter/Android monitoring dashboards.
func (s *Server) handleMobileOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	snap := s.monitor.Collect(ctx)
	sites, err := s.fetchAllSites()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	summaries := make([]MobileSiteSummary, 0, len(sites))
	for _, site := range sites {
		sum := MobileSiteSummary{
			ID:               site.ID,
			Name:             site.Name,
			Slug:             site.Slug,
			Domain:           site.Domain,
			PHPVersion:       site.PHPVersion,
			Status:           site.Status,
			CurrentRelease:   site.CurrentRelease,
			MaintenanceMode:  site.MaintenanceMode,
			SchedulerEnabled: site.SchedulerEnabled,
		}

		if s.logSvc != nil {
			if logRes, lerr := s.logSvc.ReadEntries(site.Slug, "laravel.log", "ERRORS", "", 1); lerr == nil {
				sum.ErrorCount = logRes.LevelCounts["ERROR"] +
					logRes.LevelCounts["CRITICAL"] +
					logRes.LevelCounts["ALERT"] +
					logRes.LevelCounts["EMERGENCY"]
				sum.WarningCount = logRes.LevelCounts["WARNING"]
				if len(logRes.Entries) > 0 {
					latest := logRes.Entries[0]
					latest.StackTrace = "" // keep mobile overview payload compact
					sum.LatestError = &latest
				}
			}
		}

		if workers, werr := s.supSvc.ListBySite(ctx, site.ID, site.Slug); werr == nil {
			sum.WorkersTotal = len(workers)
			for _, wk := range workers {
				if wk.RuntimeStatus == "RUNNING" {
					sum.WorkersRunning++
				}
			}
		}
		summaries = append(summaries, sum)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"server":   snap,
		"sites":    summaries,
		"postgres": s.pgSvc.Stats(ctx),
		"redis":    s.redisSvc.Stats(ctx),
	})
}
