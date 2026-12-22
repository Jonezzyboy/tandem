package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

func TestDemoRoundTrip(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	ctx := context.Background()
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.ctx = ctx
	if err := a.StartDemo(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gh.UseDemo("", gh.User{}) })
	if !a.Demo() {
		t.Fatal("demo should be on")
	}
	c, err := a.store.Load(demoChange)
	if err != nil || len(c.Legs) != 2 {
		t.Fatalf("sample change: %v %+v", err, c)
	}
	roots := a.codeRoots()
	ui := filepath.Join(roots[0], "acme", "ui")

	pr, err := gh.View(ctx, ui, demoChange)
	if err != nil || pr == nil {
		t.Fatalf("view: %v %v", pr, err)
	}
	if pr.ReviewDecision != "APPROVED" || pr.Rollup().Pass != 2 {
		t.Errorf("seeded ui PR should be approved and green: %+v", pr)
	}
	web, _ := gh.View(ctx, filepath.Join(roots[0], "acme", "web"), demoChange)
	if web == nil || web.Rollup().Fail != 1 {
		t.Errorf("seeded web PR should fail one check: %+v", web)
	}
	if reviews, _ := gh.Search(ctx, "--review-requested=@me"); len(reviews) != 2 {
		t.Errorf("review requests: %+v", reviews)
	}

	if err := gh.Merge(ctx, ui, pr.Number, "squash", pr.HeadRefOid); err != nil {
		t.Fatal(err)
	}
	merged, _ := gh.View(ctx, ui, demoChange)
	dir, _ := demoDir()
	main, _ := gitx.Run(ctx, filepath.Join(dir, "remotes", "acme", "ui.git"), "rev-parse", "main")
	if merged.State != "MERGED" || merged.MergeSHA() != strings.TrimSpace(main) {
		t.Errorf("merge should land on the bare main: %+v main=%s", merged, main)
	}

	if err := a.StopDemo(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) || a.Demo() {
		t.Errorf("demo should be gone: %v", err)
	}
}

func TestDemoIgnoresTheUsersSigningAndHooks(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TANDEM_CONFIG_DIR", dir)
	cfg := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(cfg, []byte("[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = /usr/bin/false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.ctx = context.Background()
	t.Cleanup(func() { gh.UseDemo("", gh.User{}) })
	if err := a.StartDemo(); err != nil {
		t.Fatal(err)
	}
}

func TestStartDemoReplacesAnUnreadableOne(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	dir, _ := demoDir()
	if err := os.MkdirAll(filepath.Join(dir, "remotes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "remotes", "github.json"), []byte(`[{"repo":`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp(change.Store{Home: t.TempDir()}, []string{"/mine"})
	a.ctx = context.Background()
	t.Cleanup(func() { gh.UseDemo("", gh.User{}) })
	if err := a.StartDemo(); err != nil || !a.Demo() {
		t.Fatalf("StartDemo = %v, on %v", err, a.Demo())
	}
	for _, r := range a.DefaultRoots() {
		if strings.HasPrefix(r, dir) {
			t.Errorf("the demo's folder %s is offered as a default root", r)
		}
	}
}

func TestStartDemoWaitsForTheTrain(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.trains["DEV-1"] = func() {}
	if err := a.StartDemo(); err == nil || !strings.Contains(err.Error(), "merge train is running") || a.Demo() {
		t.Fatalf("StartDemo = %v, on %v", err, a.Demo())
	}
}
