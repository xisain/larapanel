package deploy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicSwapCurrentAndLogHub(t *testing.T) {
	siteRoot := t.TempDir()
	r1 := filepath.Join(siteRoot, "releases", "20261130080000-1111111")
	r2 := filepath.Join(siteRoot, "releases", "20261130090000-2222222")
	if err := os.MkdirAll(r1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(r2, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := AtomicSwapCurrent(siteRoot, "20261130080000-1111111"); err != nil {
		t.Fatalf("swap 1: %v", err)
	}
	target, err := os.Readlink(filepath.Join(siteRoot, "current"))
	if err != nil || target != filepath.Join("releases", "20261130080000-1111111") {
		t.Fatalf("unexpected symlink target %q (err=%v)", target, err)
	}

	if err := AtomicSwapCurrent(siteRoot, "20261130090000-2222222"); err != nil {
		t.Fatalf("swap 2: %v", err)
	}
	target, _ = os.Readlink(filepath.Join(siteRoot, "current"))
	if target != filepath.Join("releases", "20261130090000-2222222") {
		t.Fatalf("unexpected symlink target after swap 2: %q", target)
	}

	// LogHub replay + live stream
	hub := NewLogHub()
	hub.Publish(10, "line 1")
	hist, done, _, ch, cancel := hub.Subscribe(10)
	defer cancel()
	if len(hist) != 1 || hist[0] != "line 1" || done {
		t.Fatalf("unexpected history: %+v done=%v", hist, done)
	}
	hub.Publish(10, "line 2")
	hub.Finish(10, "success")
	ev1 := <-ch
	ev2 := <-ch
	if ev1.Line != "line 2" || !ev2.Done || ev2.Status != "success" {
		t.Fatalf("unexpected events: %+v %+v", ev1, ev2)
	}
}

func TestNPMInstallArgsFallback(t *testing.T) {
	noLock := t.TempDir()
	args := npmInstallArgs(noLock)
	if len(args) < 5 || args[3] != "npm" || args[4] != "install" {
		t.Fatalf("expected npm install fallback when no lockfile exists, got %v", args)
	}

	withLock := t.TempDir()
	if err := os.WriteFile(filepath.Join(withLock, "package-lock.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	args = npmInstallArgs(withLock)
	if len(args) < 5 || args[3] != "npm" || args[4] != "ci" {
		t.Fatalf("expected npm ci when package-lock.json exists, got %v", args)
	}
}
