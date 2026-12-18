package main

import (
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
