package gitx

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func repo(t *testing.T, branch string) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "-b", branch)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "init")
	return dir
}

func TestDefaultBase(t *testing.T) {
	ctx := context.Background()
	if b, err := DefaultBase(ctx, repo(t, "master")); err != nil || b != (Base{Branch: "master", Ref: "master"}) {
		t.Errorf("local master: %+v, %v", b, err)
	}
	if _, err := DefaultBase(ctx, repo(t, "trunk")); err == nil {
		t.Error("trunk with no origin/HEAD was taken as the default")
	}

	bare := filepath.Join(t.TempDir(), "origin.git")
	git(t, t.TempDir(), "init", "--quiet", "--bare", "-b", "trunk", bare)
	dir := repo(t, "trunk")
	git(t, dir, "remote", "add", "origin", bare)
	git(t, dir, "push", "--quiet", "origin", "trunk")
	git(t, dir, "remote", "set-head", "origin", "trunk")
	if b, err := DefaultBase(ctx, dir); err != nil || b != (Base{Branch: "trunk", Ref: "origin/trunk"}) {
		t.Errorf("origin/HEAD trunk: %+v, %v", b, err)
	}

	git(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	git(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")
	if b, err := DefaultBase(ctx, dir); err != nil || b != (Base{Branch: "main", Ref: "origin/main"}) {
		t.Errorf("origin/HEAD dangling at master: %+v, %v", b, err)
	}
}

func TestStatusOfCountsTrackedChangesOnly(t *testing.T) {
	ctx := context.Background()
	dir := repo(t, "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("edited"), 0o644)
	os.WriteFile(filepath.Join(dir, "scratch.txt"), []byte("new"), 0o644)
	git(t, dir, "switch", "--quiet", "-c", "DEV-1")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "one")
	s, err := StatusOf(ctx, dir, "DEV-1", "main")
	if err != nil || s.Dirty != 1 || s.Ahead != 1 || s.Behind != 0 || s.Current != "DEV-1" {
		t.Errorf("status = %+v, %v", s, err)
	}
	if err := Switch(ctx, dir, "main"); err == nil {
		t.Error("switched away with an uncommitted edit")
	}
	if s, err := StatusOf(ctx, dir, "DEV-2", "main"); err != nil || s.Ahead != 0 || s.Behind != 0 || s.Current != "DEV-1" {
		t.Errorf("missing branch status = %+v, %v", s, err)
	}
	git(t, dir, "checkout", "--quiet", "--detach")
	if s, err := StatusOf(ctx, dir, "DEV-1", "main"); err != nil || s.Current != "" || s.Ahead != 1 {
		t.Errorf("detached status = %+v, %v", s, err)
	}
}

func TestRebaseAbortsOnlyItsOwnRebase(t *testing.T) {
	ctx := context.Background()
	dir := repo(t, "main")
	git(t, dir, "switch", "--quiet", "-c", "DEV-1")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("ours"), 0o644)
	git(t, dir, "commit", "--quiet", "-am", "ours")
	git(t, dir, "switch", "--quiet", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("theirs"), 0o644)
	git(t, dir, "commit", "--quiet", "-am", "theirs")
	git(t, dir, "switch", "--quiet", "DEV-1")
	merging := filepath.Join(dir, ".git", "rebase-merge")

	if err := Rebase(ctx, dir, "main"); err == nil || errors.Is(err, ErrRebasing) {
		t.Fatalf("conflicting rebase = %v, want a conflict", err)
	}
	if _, err := os.Stat(merging); !os.IsNotExist(err) {
		t.Fatal("its own conflicted rebase was left in progress")
	}

	exec.Command("git", "-C", dir, "rebase", "main").Run()
	if err := Rebase(ctx, dir, "main"); !errors.Is(err, ErrRebasing) {
		t.Fatalf("rebase over the user's = %v, want ErrRebasing", err)
	}
	if _, err := os.Stat(merging); err != nil {
		t.Fatal("the user's rebase was aborted")
	}
}
