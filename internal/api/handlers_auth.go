package api

import (
	"net/http"
)

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	hasUsers, err := s.authSvc.HasUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var user any
	if cookie, err := r.Cookie("larapanel_session"); err == nil && cookie.Value != "" {
		if u, err := s.authSvc.ValidateSession(cookie.Value); err == nil {
			user = u
		}
	}
	if user == nil && s.cfVerifier.Enabled() {
		if jwtToken := r.Header.Get("Cf-Access-Jwt-Assertion"); jwtToken != "" {
			if email, err := s.cfVerifier.Verify(r.Context(), jwtToken); err == nil {
				if u, err := s.authSvc.GetUserByEmail(email); err == nil {
					user = u
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup":        !hasUsers,
		"authenticated":      user != nil,
		"user":               user,
		"cf_access_enabled":  s.cfVerifier.Enabled(),
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	hasUsers, err := s.authSvc.HasUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if hasUsers {
		writeError(w, http.StatusConflict, "admin account already initialized")
		return
	}

	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	user, err := s.authSvc.CreateAdmin(req.Email, req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	token, expires, err := s.authSvc.CreateSession(user.ID, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.authSvc.SetSessionCookie(w, r, token, expires)
	s.audit(r, "auth.setup", "user", user.Email, nil)
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	user, err := s.authSvc.Authenticate(req.Email, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}

	token, expires, err := s.authSvc.CreateSession(user.ID, r.UserAgent(), r.RemoteAddr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.authSvc.SetSessionCookie(w, r, token, expires)
	s.audit(r, "auth.login", "user", user.Email, nil)
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("larapanel_session"); err == nil && cookie.Value != "" {
		_ = s.authSvc.DeleteSession(cookie.Value)
	}
	s.authSvc.ClearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": currentUser(r)})
}
