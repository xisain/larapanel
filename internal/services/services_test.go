package services

import (
	"strings"
	"testing"

	"larapanel/internal/model"
)

func TestUpsertKeysPreservesCommentsAndOrder(t *testing.T) {
	src := "# App config\nAPP_NAME=Demo\nDB_CONNECTION=sqlite\nDB_DATABASE=/tmp/db.sqlite\n"
	out := UpsertKeys(src, map[string]string{
		"DB_CONNECTION": "pgsql",
		"DB_DATABASE":   "app_prod",
		"DB_PASSWORD":   "s3cr#t pass",
	})

	if !strings.Contains(out, "# App config\n") {
		t.Fatalf("comment lost:\n%s", out)
	}
	if !strings.Contains(out, "DB_CONNECTION=pgsql\n") {
		t.Fatalf("DB_CONNECTION not updated:\n%s", out)
	}
	if !strings.Contains(out, `DB_PASSWORD="s3cr#t pass"`) {
		t.Fatalf("DB_PASSWORD not quoted properly:\n%s", out)
	}
}

func TestParseRedisInfo(t *testing.T) {
	sample := `# Server
redis_version:7.0.15
uptime_in_seconds:1200
# Clients
connected_clients:4
# Memory
used_memory:1048576
maxmemory:268435456
maxmemory_policy:noeviction
# Keyspace
db0:keys=42,expires=10,avg_ttl=500
db2:keys=5,expires=0,avg_ttl=0
`
	st := ParseRedisInfo(sample)
	if !st.Available || st.Version != "7.0.15" || st.MemoryPolicy != "noeviction" {
		t.Fatalf("unexpected parsed stats: %+v", st)
	}
	if len(st.Keyspace) != 2 || st.Keyspace[0].DB != 0 || st.Keyspace[0].Keys != 42 {
		t.Fatalf("unexpected keyspace: %+v", st.Keyspace)
	}
}

func TestRenderSupervisorAndCron(t *testing.T) {
	sup := NewSupervisorService(nil, "/tmp/sup", nil, "/var/www/sites", true)
	cfg, err := sup.RenderConfig("myapp", "8.4", model.QueueWorker{
		Name:          "emails",
		Connection:    "redis",
		Queue:         "emails,default",
		NumProcs:      2,
		Tries:         3,
		Timeout:       90,
		Sleep:         3,
		MaxTime:       3600,
		MemoryLimitMB: 128,
		StopWaitSecs:  60,
		AutoStart:     true,
	})
	if err != nil {
		t.Fatalf("RenderConfig: %v", err)
	}
	if !strings.Contains(cfg, "[program:larapanel-myapp-emails]") || !strings.Contains(cfg, "user=lp-myapp") || !strings.Contains(cfg, "/usr/bin/php8.4 ") {
		t.Fatalf("unexpected supervisor config:\n%s", cfg)
	}

	cron := NewCronService(nil, "/tmp/cron", "/var/www/sites", nil)
	cronOut, err := cron.Render([]CronEntry{{Slug: "myapp", PHPVersion: "8.5"}})
	if err != nil {
		t.Fatalf("cron Render: %v", err)
	}
	if !strings.Contains(cronOut, "* * * * * lp-myapp cd /var/www/sites/myapp/current && /usr/bin/php8.5 artisan schedule:run") {
		t.Fatalf("unexpected cron output:\n%s", cronOut)
	}
}

func TestPGIdentifierValidation(t *testing.T) {
	if err := model.ValidatePGIdentifier("app_prod_1"); err != nil {
		t.Fatalf("expected valid identifier, got %v", err)
	}
	for _, bad := range []string{"", "1bad", "bad;drop", "UPPER", "a-b"} {
		if err := model.ValidatePGIdentifier(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
