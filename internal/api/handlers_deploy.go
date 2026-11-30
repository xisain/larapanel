package api

import (
	"database/sql"
	"errors"
	"net/http"

	"larapanel/internal/deploy"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	deps, err := s.deployer.ListDeployments(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": deps})
}

func (s *Server) handleTriggerDeploy(w http.ResponseWriter, r *http.Request) {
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

	dep, err := s.deployer.StartDeployment(*site, "manual")
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(r, "site.deploy", "site", site.Slug, map[string]any{"deployment_id": dep.ID})
	writeJSON(w, http.StatusAccepted, map[string]any{"deployment": dep})
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	deployID, err := parseIDParam(r, "deployId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid deploy id")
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

	dep, err := s.deployer.Rollback(r.Context(), *site, deployID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "site.rollback", "site", site.Slug, map[string]any{"target_deploy_id": deployID, "release": dep.ReleaseName})
	writeJSON(w, http.StatusOK, map[string]any{"deployment": dep})
}

func (s *Server) handleDeploymentLog(w http.ResponseWriter, r *http.Request) {
	deployID, err := parseIDParam(r, "deployId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid deploy id")
		return
	}
	dep, err := s.deployer.GetDeployment(deployID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	logText, err := s.deployer.ReadDeploymentLog(deployID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployment": dep, "log": logText})
}

func (s *Server) handleWSDeploymentLog(w http.ResponseWriter, r *http.Request) {
	deployID, err := parseIDParam(r, "deployId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid deploy id")
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	history, done, status, ch, cancel := s.logHub.Subscribe(deployID)
	defer cancel()

	// Fallback to persisted log file if the process restarted or stream was already purged from memory.
	if len(history) == 0 && !done {
		if dep, err := s.deployer.GetDeployment(deployID); err == nil && (dep.Status == "success" || dep.Status == "failed") {
			if raw, _ := s.deployer.ReadDeploymentLog(deployID); raw != "" {
				_ = wsjson.Write(r.Context(), conn, deploy.LogEvent{DeployID: deployID, Line: raw})
			}
			_ = wsjson.Write(r.Context(), conn, deploy.LogEvent{DeployID: deployID, Done: true, Status: dep.Status})
			_ = conn.Close(websocket.StatusNormalClosure, "completed")
			return
		}
	}

	for _, line := range history {
		if err := wsjson.Write(r.Context(), conn, deploy.LogEvent{DeployID: deployID, Line: line}); err != nil {
			return
		}
	}
	if done {
		_ = wsjson.Write(r.Context(), conn, deploy.LogEvent{DeployID: deployID, Done: true, Status: status})
		_ = conn.Close(websocket.StatusNormalClosure, "completed")
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if err := wsjson.Write(r.Context(), conn, ev); err != nil {
				return
			}
			if ev.Done {
				_ = conn.Close(websocket.StatusNormalClosure, "completed")
				return
			}
		}
	}
}
