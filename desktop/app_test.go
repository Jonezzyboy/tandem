package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

func TestWithin(t *testing.T) {
	home := t.TempDir()
	a := NewApp(change.Store{Home: home}, nil)
	if _, err := a.within(filepath.Join(home, "ABC-1", "api")); err != nil {
		t.Errorf("path under the tandem home rejected: %v", err)
	}
	repo := t.TempDir()
	c := &change.Change{ID: "ABC-2", Branch: "ABC-2", Legs: []change.Leg{{Repo: "acme/api", Source: repo}}}
	if err := a.store.Save(c); err != nil {
		t.Fatal(err)
	}
	if _, err := a.within(filepath.Join(repo, "cmd")); err != nil {
		t.Errorf("a leg's repo rejected: %v", err)
	}
	for _, p := range []string{filepath.Dir(home), filepath.Join(home, "..", "x"), "/etc"} {
		if _, err := a.within(p); err == nil {
			t.Errorf("%s allowed", p)
		}
	}
}

func TestMergePath(t *testing.T) {
	got := mergePath("/a:/b", "/b:/c::/a:/d")
	if got != "/a:/b:/c:/d" {
		t.Errorf("mergePath = %q", got)
	}
}

func TestShellVars(t *testing.T) {
	got := shellVars("GOPRIVATE=github.com/x\x00MULTI=a\nb=c\x00PWD=/tmp\x00SHLVL=2\x00_=/usr/bin/env\x00junk\x00")
	want := map[string]string{"GOPRIVATE": "github.com/x", "MULTI": "a\nb=c"}
	if !maps.Equal(got, want) {
		t.Errorf("shellVars = %q, want %q", got, want)
	}
}

func TestSavePRsKeepsEditsMadeDuringRefresh(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	c := &change.Change{ID: "DEV-1", Branch: "DEV-1", Legs: []change.Leg{{Repo: "acme/api"}, {Repo: "acme/web"}}}
	if err := a.store.Save(c); err != nil {
		t.Fatal(err)
	}
	found, _ := a.store.Load("DEV-1")
	found.Legs[0].PR, found.Legs[0].PRURL = 7, "https://github.com/acme/api/pull/7"

	c.Title = "Edited"
	c.RemoveLeg("acme/web")
	if err := a.store.Save(c); err != nil {
		t.Fatal(err)
	}
	if err := a.savePRs("DEV-1", found); err != nil {
		t.Fatal(err)
	}
	got, _ := a.store.Load("DEV-1")
	if got.Title != "Edited" || len(got.Legs) != 1 || got.Legs[0].PR != 7 {
		t.Errorf("after savePRs: %+v", got)
	}
}

func TestSaveMovesKeepsEditsMadeMeanwhile(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	c := &change.Change{ID: "DEV-2", Legs: []change.Leg{{Repo: "acme/api", Base: "dev-1"}, {Repo: "acme/web", Base: "dev-1"}}}
	if err := a.store.Save(c); err != nil {
		t.Fatal(err)
	}
	moved, _ := a.store.Load("DEV-2")
	moved.Legs[0].Base, moved.Legs[0].BaseRef = "main", "origin/main"
	moved.Legs[1].Base = "stale"
	moves := []core.MoveResult{{Leg: &moved.Legs[0], Moved: true}, {Leg: &moved.Legs[1]}}

	c.Title = "Edited"
	if err := a.store.Save(c); err != nil {
		t.Fatal(err)
	}
	if err := a.saveMoves("DEV-2", moves); err != nil {
		t.Fatal(err)
	}
	got, _ := a.store.Load("DEV-2")
	if got.Title != "Edited" || got.Legs[0].Base != "main" || got.Legs[0].BaseRef != "origin/main" || got.Legs[1].Base != "dev-1" {
		t.Errorf("after saveMoves: %+v", got)
	}
	if err := a.saveMoves("gone", moves[1:]); err != nil {
		t.Errorf("no moves on a removed change: %v", err)
	}
}

func TestSameViewIgnoresCheckedAt(t *testing.T) {
	a := core.ChangeView{ID: "X", CheckedAt: time.Now()}
	b := a
	b.CheckedAt = a.CheckedAt.Add(time.Minute)
	if !sameView(a, b) {
		t.Error("views differing only in CheckedAt reported as changed")
	}
	b.Blocked = 1
	if sameView(a, b) {
		t.Error("different views reported as same")
	}
}

func TestMergeLocalKeepsGitHubState(t *testing.T) {
	remoteAt := time.Now().Add(-time.Minute)
	prev := core.ChangeView{Remote: true, RemoteAt: remoteAt, Blocked: 1, Legs: []core.LegView{{
		Repo: "acme/api", PR: &core.PRView{Number: 7, State: "OPEN"}, Blockers: []string{"awaiting review"},
	}}}
	next := core.ChangeView{Legs: []core.LegView{{Repo: "acme/api", Dirty: 2, OnBranch: true, Blockers: []string{}}}}
	got := core.MergeLocal(prev, next)
	l := got.Legs[0]
	if !got.Remote || !got.RemoteAt.Equal(remoteAt) || l.PR == nil || l.PR.Number != 7 {
		t.Fatalf("GitHub state lost: %+v", got)
	}
	if len(l.Blockers) != 2 || l.Blockers[1] != "uncommitted changes" || got.Blocked != 1 {
		t.Errorf("blockers = %v, blocked = %d", l.Blockers, got.Blocked)
	}
}

func TestPlural(t *testing.T) {
	if plural(1, "leg") != "1 leg" || plural(3, "leg") != "3 legs" {
		t.Error(plural(1, "leg"), plural(3, "leg"))
	}
}

func TestSettingsRoundTripAndNormalize(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	if got := loadSettings(); got.Theme != "graphite" || got.MergeMethod != "squash" || !got.DraftPRs {
		t.Fatalf("defaults = %+v", got)
	}
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	saved, err := a.SaveSettings(Settings{Theme: "nope", MergeMethod: "yolo", Editors: map[string]string{"other": "cmd:zed"}, Keys: map[string]string{"syncAll": "meta+shift+y"}})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Theme != "graphite" || saved.MergeMethod != "squash" || saved.Editors["other"] != "cmd:zed" {
		t.Errorf("normalize = %+v", saved)
	}
	if got := loadSettings(); got.Keys["syncAll"] != "meta+shift+y" || got.Editors["other"] != "cmd:zed" {
		t.Errorf("reloaded = %+v", got)
	}
	path, _ := settingsPath()
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(); got.Theme != "graphite" {
		t.Errorf("corrupt file should fall back to defaults, got %+v", got)
	}
	if bad, err := os.ReadFile(path + ".bad"); err != nil || string(bad) != "{not json" {
		t.Errorf("corrupt file should be set aside, got %q, %v", bad, err)
	}
}

func TestWindowLook(t *testing.T) {
	bg, appearance := windowLook(Settings{Theme: "paper"})
	if bg.R != 243 || appearance != mac.NSAppearanceNameAqua {
		t.Errorf("paper = %+v %q", bg, appearance)
	}
	if _, appearance := windowLook(Settings{Theme: "midnight"}); appearance != mac.NSAppearanceNameDarkAqua {
		t.Errorf("midnight appearance = %q", appearance)
	}
	if _, appearance := windowLook(Settings{Theme: "system"}); appearance != mac.DefaultAppearance {
		t.Errorf("system appearance = %q", appearance)
	}
}

func TestEditorCommand(t *testing.T) {
	apps := map[string]string{"com.jetbrains.goland": "/Apps/GoLand.app", "com.jetbrains.PhpStorm": "/Apps/PhpStorm.app"}
	editorsOnce = sync.Once{}
	findApp = func(bundle, _ string) string { return apps[bundle] }
	t.Cleanup(func() { editorsOnce = sync.Once{} })

	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "fake-editor"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TANDEM_EDITOR", "")

	repo := func(files ...string) string {
		dir := t.TempDir()
		for _, f := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, f), []byte("{}"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	goRepo, phpRepo, jsRepo, plain := repo("go.mod"), repo("backend/composer.json", "frontend/package.json"), repo("package.json"), repo("README.md")

	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.settings = normalize(Settings{Editors: map[string]string{"other": "cmd:fake-editor --wait"}})
	check := func(dir string, want ...string) {
		t.Helper()
		got, err := a.editorCommand(dir)
		if err != nil || strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("editorCommand(%s) = %v, %v; want %v", filepath.Base(dir), got, err, want)
		}
	}
	check(goRepo, "open", "-a", "/Apps/GoLand.app", goRepo)
	check(phpRepo, "open", "-a", "/Apps/PhpStorm.app", phpRepo)
	// WebStorm is not installed, so JS falls back to the "other" command.
	check(jsRepo, "/bin/sh", "-c", `fake-editor --wait "$0"`, jsRepo)
	check(plain, "/bin/sh", "-c", `fake-editor --wait "$0"`, plain)
	// A file opens in its repo's editor.
	if err := os.WriteFile(filepath.Join(goRepo, ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	proto := filepath.Join(goRepo, "proto", "a.proto")
	os.MkdirAll(filepath.Dir(proto), 0o755)
	os.WriteFile(proto, nil, 0o644)
	check(proto, "open", "-a", "/Apps/GoLand.app", proto)

	a.settings.Editors["other"] = "webstorm"
	if _, err := a.editorCommand(jsRepo); err == nil || !strings.Contains(err.Error(), "WebStorm isn't installed") {
		t.Errorf("missing app everywhere: %v", err)
	}
}

func TestEditorSettingsDefaults(t *testing.T) {
	d := defaultSettings()
	if d.Editors["go"] != "goland" || d.Editors["php"] != "phpstorm" || d.Editors["js"] != "webstorm" || d.Editors["other"] != "cmd:" {
		t.Errorf("defaults = %v", d.Editors)
	}
	kept := normalize(Settings{Editors: map[string]string{"go": "vscode"}})
	if kept.Editors["go"] != "vscode" || kept.Editors["php"] != "phpstorm" {
		t.Errorf("partial editors = %v", kept.Editors)
	}
}

func TestGuessTicketSignedOut(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	if got := a.GuessTicket("DEV-1"); got.Key != "" {
		t.Errorf("linked %+v with no Jira site", got)
	}
	if _, err := a.SaveSettings(Settings{Jira: JiraSettings{Site: "chive.atlassian.net"}}); err != nil {
		t.Fatal(err)
	}
	if got := a.GuessTicket("feature/DEV-12-login"); got.URL != "https://chive.atlassian.net/browse/DEV-12" || !got.NoAccess {
		t.Errorf("capitalised key = %+v", got)
	}
	for _, branch := range []string{"feature/dev-12-login", "feature/user-identity-mapping"} {
		if got := a.GuessTicket(branch); got.Key != "" {
			t.Errorf("GuessTicket(%q) = %+v, want unlinked", branch, got)
		}
	}
}

func TestActionsWaitOutBackgroundButNotOtherHolders(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	if err := a.store.Save(&change.Change{ID: "DEV-1", Branch: "DEV-1"}); err != nil {
		t.Fatal(err)
	}
	a.ctx = context.Background()
	release, err := a.claim("DEV-1", "the merge train")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Rename("DEV-1", "held"); !errors.Is(err, errBusy) || !strings.Contains(err.Error(), "the merge train") {
		t.Fatalf("rename while held: %v, want errBusy naming the train", err)
	}
	if _, err := a.Check("DEV-1", "", false); !errors.Is(err, errBusy) {
		t.Fatalf("checks while held: %v, want errBusy", err)
	}
	if _, err := a.claim("DEV-1", background); !errors.Is(err, errBusy) {
		t.Fatalf("background claim while held: %v, want errBusy", err)
	}
	if _, err := a.claim("DEV-1", "a sync"); err == nil || !strings.HasPrefix(err.Error(), "Tandem is busy with ") {
		t.Errorf("busy error %v lost the prefix the UI retries on", err)
	}
	if busy := a.Busy(); len(busy) != 1 || busy[0].What != "the merge train" {
		t.Errorf("Busy() = %+v", busy)
	}
	freed := make(chan error)
	go func() { freed <- a.WaitFree("DEV-1") }()
	release()
	if err := <-freed; err != nil {
		t.Fatalf("WaitFree: %v", err)
	}

	release, err = a.claim("DEV-1", background)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, release)
	if err := a.Rename("DEV-1", "after a refresh"); err != nil {
		t.Fatalf("rename behind a background update: %v, want it to wait", err)
	}
	t.Cleanup(func() { waitIdle(a) })
	done, err := a.startChecks("DEV-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Rename("DEV-1", "while checking"); err != nil {
		t.Errorf("rename while checks run: %v", err)
	}
	for name, call := range map[string]func() error{
		"sync":   func() error { _, err := a.Sync("DEV-1"); return err },
		"switch": func() error { _, err := a.Switch("DEV-1", true); return err },
		"checks": func() error { _, err := a.Check("DEV-1", "", false); return err },
	} {
		if err := call(); !errors.Is(err, errChecking) {
			t.Errorf("%s while checks run: %v, want errChecking", name, err)
		}
	}
	done()
	unlock, err := a.claim("DEV-1", "a rename")
	if err != nil {
		t.Fatalf("claim once free: %v", err)
	}
	unlock()
}

func TestStackPartsInSummariesAndJiraHold(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	now := time.Now()
	for _, c := range []*change.Change{
		{ID: "DEV-1", Branch: "DEV-1", Created: now},
		{ID: "DEV-1-2", Branch: "DEV-1-2", Parent: "DEV-1", Created: now.Add(time.Second)},
		{ID: "DEV-7", Branch: "DEV-7", Created: now.Add(time.Minute)},
	} {
		if err := a.store.Save(c); err != nil {
			t.Fatal(err)
		}
	}
	parts := map[string]ChangeSummary{}
	for _, s := range a.Changes() {
		parts[s.ID] = s
	}
	if parts["DEV-1"].Part != 1 || parts["DEV-1-2"].Part != 2 || parts["DEV-1-2"].Parent != "DEV-1" || parts["DEV-7"].Part != 0 {
		t.Errorf("summaries: %+v", parts)
	}

	merged := core.ChangeView{Remote: true, Legs: []core.LegView{{PR: &core.PRView{State: "MERGED"}}}}
	a.views["DEV-1"] = merged
	if rest := a.unmergedParts("DEV-1"); len(rest) != 1 || rest[0] != "DEV-1-2" {
		t.Errorf("DEV-1 would move Jira with DEV-1-2 open: %v", rest)
	}
	a.views["DEV-1-2"] = merged
	if rest := a.unmergedParts("DEV-1-2"); len(rest) != 0 {
		t.Errorf("whole stack merged, still held by %v", rest)
	}
}

func TestRefreshAskedForMidRunGoesAgain(t *testing.T) {
	a := &App{inflight: map[string]bool{}}
	if !a.begin("k") || a.begin("k") || a.begin("k") {
		t.Fatal("begin should claim once and refuse while running")
	}
	if !a.end("k") {
		t.Error("end should ask for one more pass after a refused begin")
	}
	if a.end("k") {
		t.Error("end should release once no refresh was asked for")
	}
	if !a.begin("k") {
		t.Error("key not released")
	}
}

func TestForgetGoneDropsViewsOfRemovedChanges(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	kept := &change.Change{ID: "DEV-1", Branch: "DEV-1"}
	a.views["DEV-1"], a.views["DEV-2"] = core.ChangeView{ID: "DEV-1"}, core.ChangeView{ID: "DEV-2"}
	a.goup["DEV-2|acme/api|.|m|r"] = ""
	a.forgetGone([]*change.Change{kept})
	if _, ok := a.views["DEV-2"]; ok || len(a.goup) != 0 {
		t.Errorf("DEV-2 kept: views %v goup %v", slices.Collect(maps.Keys(a.views)), a.goup)
	}
	if _, ok := a.views["DEV-1"]; !ok {
		t.Error("dropped the view of a change still on disk")
	}
}

func TestAdoptOldConfigMovesTheFormerFolderOnce(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", "")
	base := t.TempDir()
	old := filepath.Join(base, oldBundleID)
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "settings.json"), []byte(`{"theme":"riso"}`), 0o644)

	adoptOldConfig(base)
	if b, _ := os.ReadFile(filepath.Join(base, bundleID, "settings.json")); string(b) != `{"theme":"riso"}` {
		t.Fatalf("settings not carried over: %q", b)
	}

	os.MkdirAll(old, 0o755)
	adoptOldConfig(base)
	if _, err := os.Stat(old); err != nil {
		t.Fatal("a second run should leave a reappeared old folder alone")
	}
}
