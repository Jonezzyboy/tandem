package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestSandboxGitConfigRewritesSSH(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	cfg, err := writeGitConfig(sandboxGitConfig)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "ls-remote", "--get-url", "git@github.com:acme/widgets.git")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+cfg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "https://github.com/acme/widgets.git" {
		t.Fatalf("remote resolves to %q", got)
	}
}
