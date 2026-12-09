package services

import (
	"bytes"
	"strings"
	"testing"

	"larapanel/internal/model"
	"larapanel/internal/sysuser"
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

	nwCfg, err := sup.RenderNightwatchConfig("myapp", "8.4", 2408)
	if err != nil {
		t.Fatalf("RenderNightwatchConfig: %v", err)
	}
	if !strings.Contains(nwCfg, "[program:larapanel-nightwatch-myapp]") ||
		!strings.Contains(nwCfg, "/usr/bin/php8.4 /var/www/sites/myapp/current/artisan nightwatch:agent") ||
		!strings.Contains(nwCfg, `NIGHTWATCH_INGEST_URI="127.0.0.1:2408"`) {
		t.Fatalf("unexpected nightwatch config:\n%s", nwCfg)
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

func TestParseArtisanCommand(t *testing.T) {
	args, err := ParseArtisanCommand(`php artisan db:seed --class="Database\\Seeders\\UserSeeder" --force`)
	if err != nil {
		t.Fatalf("ParseArtisanCommand valid failed: %v", err)
	}
	want := []string{"db:seed", `--class=Database\Seeders\UserSeeder`, "--force", "--no-interaction"}
	if len(args) != len(want) {
		t.Fatalf("got %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("arg[%d]=%q, want %q", i, args[i], want[i])
		}
	}

	args2, err := ParseArtisanCommand("migrate:status -n")
	if err != nil || len(args2) != 2 || args2[0] != "migrate:status" || args2[1] != "-n" {
		t.Fatalf("unexpected args2: %v err=%v", args2, err)
	}

	rejected := []string{
		"",
		"php -r \"system('id');\"",
		"php --version",
		"db:seed; cat /etc/passwd",
		"route:list | grep admin",
		"about && id",
		"db:seed > /tmp/out",
		"tinker",
		"queue:work",
		"serve",
		"db:seed --class=\"unclosed",
	}
	for _, bad := range rejected {
		if got, err := ParseArtisanCommand(bad); err == nil {
			t.Fatalf("expected rejection for %q, got %v", bad, got)
		}
	}
}

func TestParseLaravelLog(t *testing.T) {
	sample := `[2026-12-07 09:00:01] production.INFO: App booted {"env":"prod"}
[2026-12-07 09:05:12] production.ERROR: SQLSTATE[42P01]: Undefined table {"exception":"[object] (PDOException(code: 42P01): Undefined table at /var/www/sites/demo/releases/20261207-abc/app/Http/Controllers/UserController.php:42)
[stacktrace]
#0 /var/www/sites/demo/releases/20261207-abc/vendor/laravel/framework/src/Illuminate/Database/Connection.php(410): PDO->prepare()
"}
`
	entries, counts := ParseLaravelLog(sample, "ERRORS", "", 50)
	if counts["INFO"] != 1 || counts["ERROR"] != 1 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 error entry, got %d", len(entries))
	}
	e := entries[0]
	if e.Level != "ERROR" || e.File != "app/Http/Controllers/UserController.php" || e.Line != 42 {
		t.Fatalf("unexpected parsed error entry: %+v", e)
	}
	if !strings.Contains(e.StackTrace, "[stacktrace]") {
		t.Fatalf("expected stacktrace to be preserved, got %q", e.StackTrace)
	}
}

func TestStorageServicePathJail(t *testing.T) {
	mgr := sysuser.NewManager(t.TempDir(), true)
	svc := NewStorageService(mgr)

	// Path traversal attempts must be rejected
	for _, bad := range []string{"../.env", "../../ssh/id_ed25519", "app/../../.env"} {
		if _, _, err := svc.ResolveSafePath("demo", bad); err == nil {
			t.Fatalf("expected path traversal rejection for %q", bad)
		}
	}

	// Protected core dirs cannot be deleted
	if err := svc.Delete("demo", "app/public"); err == nil {
		t.Fatalf("expected error deleting protected dir app/public")
	}

	// Create folder, upload, list, preview, delete
	if _, err := svc.Mkdir("demo", "app/public", "avatars"); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	entry, err := svc.SaveUpload("demo", "app/public/avatars", "hello.txt", bytes.NewBufferString("hello storage"))
	if err != nil || entry.Path != "app/public/avatars/hello.txt" {
		t.Fatalf("SaveUpload: entry=%+v err=%v", entry, err)
	}
	listRes, err := svc.List("demo", "app/public/avatars")
	if err != nil || listRes.ItemCount != 1 {
		t.Fatalf("List: res=%+v err=%v", listRes, err)
	}
	prev, err := svc.PreviewText("demo", "app/public/avatars/hello.txt")
	if err != nil || prev.Content != "hello storage" {
		t.Fatalf("PreviewText: prev=%+v err=%v", prev, err)
	}
	if err := svc.Delete("demo", "app/public/avatars/hello.txt"); err != nil {
		t.Fatalf("Delete file: %v", err)
	}
}
