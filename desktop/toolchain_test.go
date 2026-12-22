package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonezzyboy/tandem/internal/change"
)

func inSandbox(t *testing.T) {
	old := sandboxed
	sandboxed = func() bool { return true }
	t.Cleanup(func() { sandboxed = old })
}

func TestSandboxRefusesToolchainJobs(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, []string{t.TempDir()})
	if err := needToolchain("Checking", "td check"); err != nil {
		t.Fatalf("outside the sandbox: %v", err)
	}
	inSandbox(t)
	if !a.Sandboxed() {
		t.Error("Sandboxed() = false")
	}
	if _, err := a.Check("DEV-1", "", false); err == nil || !strings.Contains(err.Error(), "td check") {
		t.Errorf("Check err = %v", err)
	}
	if _, err := a.Pin("DEV-1"); err == nil || !strings.Contains(err.Error(), "td pin") {
		t.Errorf("Pin err = %v", err)
	}
	if err := a.TesterBuild("DEV-1", "acme/web", "."); err == nil {
		t.Error("TesterBuild ran in the sandbox")
	}
	if b, err := a.TesterBuilds("DEV-1"); err != nil || len(b) != 0 {
		t.Errorf("TesterBuilds = %v, %v", b, err)
	}
	if _, err := a.CheckUpdate(); err != errAppStoreUpdates {
		t.Errorf("CheckUpdate err = %v", err)
	}
}

func TestSandboxEditorsGoThroughLaunchServices(t *testing.T) {
	inSandbox(t)
	if _, err := commandFor("subl -n", "/tmp/x"); err == nil {
		t.Error("a custom editor command ran in the sandbox")
	}
	cmd, err := commandFor("", "/tmp/x")
	if err != nil || cmd[0] != "open" || cmd[len(cmd)-1] != "/tmp/x" {
		t.Errorf("fallback = %v, %v", cmd, err)
	}
}

func TestSandboxKeepsChangesInTheChosenFolder(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	t.Setenv("TANDEM_HOME", "")
	inSandbox(t)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".tandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := NewApp(change.Store{Home: filepath.Join(t.TempDir(), ".tandem")}, nil)
	a.settings.Roots = []string{root}
	// Cancelled, so the background refresh this starts reads nothing from GitHub.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.ctx = ctx
	a.reopen()
	if want := filepath.Join(root, ".tandem"); a.TandemHome() != want {
		t.Errorf("TandemHome = %s, want %s", a.TandemHome(), want)
	}
}

func TestSandboxStaysQuietAboutAnUngrantedFolder(t *testing.T) {
	inSandbox(t)
	home := filepath.Join(t.TempDir(), ".tandem")
	if err := os.Mkdir(home, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(home, 0o755) })
	a := NewApp(change.Store{Home: home}, []string{home})
	a.ctx = context.Background()
	if p, err := a.CleanPlan(); err != nil || len(p) != 0 {
		t.Errorf("CleanPlan = %v, %v", p, err)
	}
	if _, err := a.TesterState(); err != nil {
		t.Errorf("TesterState err = %v", err)
	}
	if r := a.CodeRoots(); !r[0].Blocked {
		t.Errorf("CodeRoots = %+v", r)
	}
	if it := a.setupRoots(); it.OK || !strings.Contains(it.Detail, "permission") {
		t.Errorf("setupRoots = %+v", it)
	}
}
