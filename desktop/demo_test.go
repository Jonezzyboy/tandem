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
