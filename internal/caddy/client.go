package caddy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"larapanel/internal/model"
)

// Client pushes declarative configurations to Caddy's localhost Admin API and persists caddy.json.
type Client struct {
	adminURL     string
	configPath   string
	sitesBaseDir string
	devMode      bool
	httpClient   *http.Client
}

// NewClient constructs a Caddy Admin API client.
func NewClient(adminURL, configPath, sitesBaseDir string, devMode bool) *Client {
	return &Client{
		adminURL:     adminURL,
		configPath:   configPath,
		sitesBaseDir: sitesBaseDir,
		devMode:      devMode,
		httpClient:   &http.Client{Timeout: 8 * time.Second},
	}
}

// Sync builds the full Caddy config for sites, persists it to disk, and loads it via POST /load.
func (c *Client) Sync(ctx context.Context, sites []model.Site) error {
	cfg := BuildConfig(sites, c.sitesBaseDir)
	payload, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal caddy config: %w", err)
	}
	payload = append(payload, '\n')

	if c.configPath != "" {
		if err := model.AtomicWriteFile(c.configPath, payload, 0o644); err != nil {
			return fmt.Errorf("write caddy config file: %w", err)
		}
	}

	if c.devMode {
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.adminURL+"/load", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create caddy request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("post caddy /load: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("caddy /load HTTP %d: %s", resp.StatusCode, string(body))
	}
	return nil
}
