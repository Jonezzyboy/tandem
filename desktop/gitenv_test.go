package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonezzyboy/tandem/internal/gh"
)

func sandboxGit(t *testing.T, dir, token string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "gitconfig"), "TANDEM_GITHUB_TOKEN="+token)
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestSandboxGitConfig(t *testing.T) {
	dir := t.TempDir()
	user := &gh.User{ID: 42, Login: "sam", Name: `Sam "S" Smith`}
	if err := writeGitConfig(dir, "tok", user); err != nil {
		t.Fatal(err)
	}
	if got := sandboxGit(t, dir, "tok", "ls-remote", "--get-url", "git@github.com:acme/widgets.git"); got != "https://github.com/acme/widgets.git" {
		t.Errorf("remote resolves to %q", got)
	}
	if got := sandboxGit(t, dir, "tok", "credential", "fill"); !strings.Contains(got, "password=tok") {
		t.Errorf("credential fill = %q", got)
	}
	if got := sandboxGit(t, dir, "tok", "config", "user.name"); got != `Sam "S" Smith` {
		t.Errorf("user.name = %q", got)
	}
	if got := sandboxGit(t, dir, "tok", "config", "user.email"); got != "42+sam@users.noreply.github.com" {
		t.Errorf("user.email = %q", got)
	}

	// A launch that can't look the user up keeps the identity it had.
	if err := writeGitConfig(dir, "tok", nil); err != nil {
		t.Fatal(err)
	}
	if got := sandboxGit(t, dir, "tok", "config", "user.email"); got != "42+sam@users.noreply.github.com" {
		t.Errorf("user.email after offline launch = %q", got)
	}

	if err := writeGitConfig(dir, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "identity")); !os.IsNotExist(err) {
		t.Errorf("identity kept after sign-out: %v", err)
	}
}

func TestGitIdentityPrefersPublicEmail(t *testing.T) {
	got := gitIdentity(gh.User{ID: 1, Login: "sam", Email: "sam@example.com"})
	if !strings.Contains(got, `name = "sam"`) || !strings.Contains(got, `email = "sam@example.com"`) {
		t.Errorf("gitIdentity = %q", got)
	}
}
