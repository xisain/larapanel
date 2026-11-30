package caddy

import (
	"encoding/json"
	"strings"
	"testing"

	"larapanel/internal/model"
)

func TestBuildConfigCloudflareTunnelLoopback(t *testing.T) {
	sites := []model.Site{
		{
			Slug:       "my-app",
			Domain:     "app.example.com",
			Aliases:    []string{"www.app.example.com"},
			ForceHTTPS: true,
			PHPVersion: "8.4",
		},
	}

	cfg := BuildConfig(sites, "/var/www/sites")
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal caddy config: %v", err)
	}
	text := string(raw)

	checks := []string{
		`"127.0.0.1:2019"`,
		`"127.0.0.1:80"`,
		`"disable":true`,
		`"127.0.0.1/32"`,
		`"app.example.com"`,
		`"www.app.example.com"`,
		`"/.env*"`,
		`"unix//run/php/larapanel-8.4-my-app.sock"`,
		`"HTTPS":"on"`,
		`"first_exist_fallback"`,
		`"/var/www/sites/my-app/current/public"`,
	}
	for _, want := range checks {
		if !strings.Contains(text, want) {
			t.Fatalf("caddy config missing %s\nfull: %s", want, text)
		}
	}
}
