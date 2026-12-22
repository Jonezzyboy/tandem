package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonezzyboy/tandem/internal/gitx"
)

func mkRepo(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestResolve(t *testing.T) {
	root := t.TempDir()
	mkRepo(t, filepath.Join(root, "acme", "orchestrator"))
	mkRepo(t, filepath.Join(root, "acme", "grpc"))
	mkRepo(t, filepath.Join(root, "globex", "grpc"))
	mkRepo(t, filepath.Join(root, ".tandem", "DEV-1", "orchestrator"))

	r, err := Resolve([]string{root}, "orchestrator")
	if err != nil || r.Name != "acme/orchestrator" {
		t.Fatalf("bare name: %+v, %v", r, err)
	}
	if r, err := Resolve([]string{root}, "globex/grpc"); err != nil || r.Path != filepath.Join(root, "globex", "grpc") {
		t.Fatalf("vendor/repo: %+v, %v", r, err)
	}
	if _, err := Resolve([]string{root}, "grpc"); err == nil || !strings.Contains(err.Error(), "acme/grpc, globex/grpc") {
		t.Fatalf("ambiguous: %v", err)
	}
	if _, err := Resolve([]string{root}, "missing"); err == nil {
		t.Fatal("missing repo resolved")
	}
}

func TestList(t *testing.T) {
	root := t.TempDir()
	mkRepo(t, filepath.Join(root, "acme", "api"))
	mkRepo(t, filepath.Join(root, "acme", "web"))
	mkRepo(t, filepath.Join(root, ".tandem", "DEV-1", "api"))
	if err := os.MkdirAll(filepath.Join(root, "acme", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "linked")
	mkRepo(t, elsewhere)
	if err := os.Symlink(elsewhere, filepath.Join(root, "acme", "linked")); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range List([]string{root}) {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "acme/api,acme/linked,acme/web" {
		t.Errorf("List = %v", names)
	}
}

func TestAddWorktreeReusesOnlyItsOwnCheckout(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	ctx := context.Background()
	clone := func() string {
		dir := t.TempDir()
		for _, args := range [][]string{{"init", "--quiet", "-b", "main"}, {"commit", "--quiet", "--allow-empty", "-m", "init"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		return dir
	}
	src, other := clone(), clone()
	dst := filepath.Join(t.TempDir(), "wt")
	base := gitx.Base{Ref: "main"}
	if created, err := AddWorktree(ctx, src, dst, "DEV-1", base); err != nil || !created {
		t.Fatalf("first add = %v, %v", created, err)
	}
	if created, err := AddWorktree(ctx, src, dst, "DEV-1", base); err != nil || created {
		t.Errorf("re-add of the same branch = %v, %v, want reused", created, err)
	}
	if _, err := AddWorktree(ctx, src, dst, "DEV-2", base); err == nil {
		t.Error("reused a checkout on another branch")
	}
	if _, err := AddWorktree(ctx, other, dst, "DEV-1", base); err == nil {
		t.Error("reused another repo's checkout")
	}
}

func TestHomeIn(t *testing.T) {
	t.Setenv("TANDEM_HOME", "")
	a, b := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(b, ".tandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := HomeIn([]string{a, b}); got != filepath.Join(b, ".tandem") {
		t.Errorf("with changes under the second root: %s", got)
	}
	usual := filepath.Join(UserHome(), "code", ".tandem")
	want := usual
	if !readable(usual) {
		want = filepath.Join(a, ".tandem")
	}
	if got := HomeIn([]string{a}); got != want {
		t.Errorf("with no changes under the root: %s, want %s", got, want)
	}
	if got := HomeIn(nil); got != usual {
		t.Errorf("with no roots: %s", got)
	}
	t.Setenv("TANDEM_HOME", "/elsewhere")
	if got := HomeIn([]string{b}); got != "/elsewhere" {
		t.Errorf("with TANDEM_HOME: %s", got)
	}
}
