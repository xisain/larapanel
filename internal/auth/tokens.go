package auth

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"larapanel/internal/crypto"
)

// APIToken represents a revocable Personal Access Token for mobile/API clients.
type APIToken struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	Scope       string     `json:"scope"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// CreateAPIToken generates a new Bearer token (`lp_...`), stores its SHA-256 hash, and returns the plaintext once.
func (s *Service) CreateAPIToken(userID int64, name, scope string) (*APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return nil, "", errors.New("token name must be between 1 and 64 characters")
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "read"
	}
	if scope != "read" && scope != "full" {
		return nil, "", fmt.Errorf("invalid scope %q: must be 'read' or 'full'", scope)
	}

	hexPart, err := crypto.RandomHex(24)
	if err != nil {
		return nil, "", err
	}
	plain := "lp_" + hexPart
	prefix := plain[:11]
	hash := crypto.SHA256Hex(plain)

	res, err := s.db.Exec(
		`INSERT INTO api_tokens (user_id, name, token_prefix, token_hash, scope) VALUES (?, ?, ?, ?, ?)`,
		userID, name, prefix, hash, scope,
	)
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()

	var tok APIToken
	err = s.db.QueryRow(
		`SELECT id, name, token_prefix, scope, created_at FROM api_tokens WHERE id = ?`,
		id,
	).Scan(&tok.ID, &tok.Name, &tok.TokenPrefix, &tok.Scope, &tok.CreatedAt)
	if err != nil {
		return nil, "", err
	}
	return &tok, plain, nil
}

// ListAPITokens lists all active API tokens for a user.
func (s *Service) ListAPITokens(userID int64) ([]APIToken, error) {
	rows, err := s.db.Query(`
		SELECT id, name, token_prefix, scope, last_used_at, created_at
		FROM api_tokens
		WHERE user_id = ?
		ORDER BY id DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]APIToken, 0)
	for rows.Next() {
		var t APIToken
		var lastUsed sql.NullTime
		if err := rows.Scan(&t.ID, &t.Name, &t.TokenPrefix, &t.Scope, &lastUsed, &t.CreatedAt); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			tm := lastUsed.Time
			t.LastUsedAt = &tm
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteAPIToken revokes a token owned by userID.
func (s *Service) DeleteAPIToken(userID, tokenID int64) error {
	res, err := s.db.Exec(`DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, tokenID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ValidateAPIToken verifies a Bearer token and returns the owning user and token scope.
func (s *Service) ValidateAPIToken(rawToken string) (*User, string, error) {
	if !strings.HasPrefix(rawToken, "lp_") || len(rawToken) < 20 {
		return nil, "", errors.New("invalid api token format")
	}
	hash := crypto.SHA256Hex(rawToken)
	var u User
	var tokenID int64
	var scope string
	err := s.db.QueryRow(`
		SELECT t.id, t.scope, u.id, u.email, u.created_at
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = ?
	`, hash).Scan(&tokenID, &scope, &u.ID, &u.Email, &u.CreatedAt)
	if err != nil {
		return nil, "", err
	}
	_, _ = s.db.Exec(`UPDATE api_tokens SET last_used_at = CURRENT_TIMESTAMP WHERE id = ?`, tokenID)
	return &u, scope, nil
}
