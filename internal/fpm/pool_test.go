package fpm

import (
	"context"
	"os"
	"strings"
	"testing"

	"larapanel/internal/model"
)

func TestRenderPoolAndSwitchVersion(t *testing.T) {
	baseDir := t.TempDir()
	mgr := NewManager(baseDir, "", "/var/www/sites", true)

	site83 := model.Site{
		Slug:             "blog",
		PHPVersion:       "8.3",
		FPMMaxChildren:   6,
		FPMMemoryLimitMB: 128,
	}
	out, err := mgr.RenderPool(site83)
	if err != nil {
		t.Fatalf("RenderPool: %v", err)
	}
	checks := []string{
		"[larapanel-8.3-blog]",
		"user = lp-blog",
		"listen = /run/php/larapanel-8.3-blog.sock",
		"listen.owner = caddy",
		"pm = ondemand",
		"pm.max_children = 6",
		"php_admin_value[memory_limit] = 128M",
		"php_admin_value[open_basedir] = /var/www/sites/blog:/tmp:/usr/share/php",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Fatalf("pool config missing %q\n%s", want, out)
		}
	}

	if err := mgr.WritePool(site83); err != nil {
		t.Fatalf("WritePool 8.3: %v", err)
	}
	if _, err := os.Stat(mgr.PoolPath("8.3", "blog")); err != nil {
		t.Fatalf("expected 8.3 pool file: %v", err)
	}

	site85 := site83
	site85.PHPVersion = "8.5"
	synced := false
	if err := mgr.SwitchVersion(context.Background(), "8.3", site85, func(context.Context) error {
		synced = true
		return nil
	}); err != nil {
		t.Fatalf("SwitchVersion: %v", err)
	}
	if !synced {
		t.Fatalf("expected syncCaddy callback to run")
	}
	if _, err := os.Stat(mgr.PoolPath("8.3", "blog")); !os.IsNotExist(err) {
		t.Fatalf("expected old 8.3 pool file to be removed")
	}
	raw85, err := os.ReadFile(mgr.PoolPath("8.5", "blog"))
	if err != nil || !strings.Contains(string(raw85), "/run/php/larapanel-8.5-blog.sock") {
		t.Fatalf("expected 8.5 pool file with versioned socket, err=%v", err)
	}
}
