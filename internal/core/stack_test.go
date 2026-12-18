package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

func ids(line []*change.Change) string {
	var s []string
	for _, c := range line {
		s = append(s, c.ID)
	}
	return strings.Join(s, " ")
}

// prOn records repo's PR for branch, targeting base.
func (f *fixture) prOn(repo, branch string, number int, state, base string) {
	json := fmt.Sprintf(`{"number":%d,"url":"https://github.com/acme/%s/pull/%d","state":"%s","body":"","isDraft":false,"reviewDecision":"","headRefOid":"__HEAD__","baseRefName":"%s","statusCheckRollup":[],"mergeCommit":null}`,
		number, repo, number, state, base)
	write(f.t, filepath.Join(f.ghDir, repo+"."+branch+".json"), json, 0o644)
}

func TestPartStacksOnParentAndMovesUpOnceItMerges(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	name, err := NextPartName(f.store, c)
	if err != nil || name != "DEV-1-2" {
		t.Fatalf("next part %q, %v", name, err)
	}
	proto, _ := c.Leg("proto")
	part, results, err := Start(ctx, f.store, name, "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results[0].Err)
	}
	pl := &part.Legs[0]
	if part.Parent != "DEV-1" || part.Title != "Retries" || pl.Base != "DEV-1" || pl.BaseRef != "DEV-1" {
		t.Fatalf("part %+v, leg %+v", part, pl)
	}
	f.commit(*pl, "part.txt", "part")
	run(t, pl.Dir(), "git", "push", "--quiet", "-u", "origin", "DEV-1-2")
	pl.PR = 7

	all, _ := f.store.List()
	if got := ids(Stack(all, c)); got != "DEV-1 DEV-1-2" {
		t.Errorf("stack %q", got)
	}
	if _, err := NextPartName(f.store, c); err == nil {
		t.Error("a second part was allowed on DEV-1")
	}
	if n, _ := NextPartName(f.store, part); n != "DEV-1-3" {
		t.Errorf("third part named %q", n)
	}

	if CanMoveUp(ctx, part, []*change.Change{c}) {
		t.Fatal("can move up before the parent merged")
	}
	if moved := MoveUp(ctx, part, []*change.Change{c}, false); len(moved) != 0 {
		t.Fatalf("moved before the parent merged: %+v", moved)
	}
	// Squash-merge DEV-1 as GitHub would, leaving the clone on main so the move
	// has to happen in a worktree of its own.
	run(t, proto.Dir(), "git", "switch", "--quiet", "main")
	run(t, proto.Dir(), "git", "merge", "--quiet", "--squash", "DEV-1")
	run(t, proto.Dir(), "git", "commit", "--quiet", "-m", "DEV-1 squashed")
	run(t, proto.Dir(), "git", "push", "--quiet", "origin", "main")
	f.prOn("proto", "DEV-1", 6, "MERGED", "main")
	if !CanMoveUp(ctx, part, []*change.Change{c}) {
		t.Fatal("can't move up once the parent merged")
	}

	run(t, proto.Dir(), "git", "switch", "--quiet", "DEV-1-2")
	f.commit(*pl, "local.txt", "not pushed")
	run(t, proto.Dir(), "git", "switch", "--quiet", "main")
	moved := MoveUp(ctx, part, []*change.Change{c}, false)
	if len(moved) != 1 || moved[0].Moved || !strings.Contains(moved[0].Message, "not pushed") {
		t.Fatalf("moved a branch with unpushed commits: %+v", moved)
	}
	run(t, proto.Dir(), "git", "push", "--quiet", "origin", "DEV-1-2")

	moved = MoveUp(ctx, part, []*change.Change{c}, false)
	if len(moved) != 1 || !moved[0].Moved || !moved[0].Pushed || moved[0].Err != nil {
		t.Fatalf("move: %+v", moved)
	}
	if pl.Base != "main" || pl.BaseRef != "origin/main" {
		t.Errorf("leg now on %s (%s)", pl.Base, pl.BaseRef)
	}
	if got := run(t, proto.Dir(), "git", "log", "--format=%s", "origin/main..origin/DEV-1-2"); got != "change local.txt\nchange part.txt" {
		t.Errorf("part's commits over main:\n%s", got)
	}
	if cur := run(t, proto.Dir(), "git", "branch", "--show-current"); cur != "main" {
		t.Errorf("the clone was left on %s", cur)
	}
	if wt := run(t, proto.Dir(), "git", "worktree", "list"); strings.Count(wt, "\n") != 0 {
		t.Errorf("temporary worktree left behind:\n%s", wt)
	}
	edited, _ := os.ReadFile(filepath.Join(f.ghDir, "edited"))
	if !strings.Contains(string(edited), "proto pr edit 7 --base main") {
		t.Errorf("PR not retargeted: %q", edited)
	}
	if again := MoveUp(ctx, part, []*change.Change{c}, false); len(again) != 0 {
		t.Errorf("moved twice: %+v", again)
	}
}

func TestPartStacksOnNearestPartWithTheRepo(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	mid, results, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results[0].Err)
	}
	top, results, err := Start(ctx, f.store, "DEV-1-3", "", []workspace.Repo{{Name: api.Repo, Path: api.Source}}, StartOptions{Parent: mid.ID})
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results[0].Err)
	}
	if l := top.Legs[0]; l.Base != "DEV-1" || l.BaseRef != "DEV-1" {
		t.Fatalf("api leg cut from %s (%s), want DEV-1", l.Base, l.BaseRef)
	}
	if got := ids(Ancestors(f.store, top)); got != "DEV-1-2 DEV-1" {
		t.Errorf("ancestors %q", got)
	}
}

func TestStartPicksUpAStackMadeByHand(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	run(t, r.Path, "git", "switch", "--quiet", "-c", "DEV-1")
	f.commit(change.Leg{Source: r.Path}, "one.txt", "one")
	run(t, r.Path, "git", "switch", "--quiet", "-c", "DEV-2")
	f.commit(change.Leg{Source: r.Path}, "two.txt", "two")
	run(t, r.Path, "git", "push", "--quiet", "-u", "origin", "DEV-1", "DEV-2")
	f.prOn("proto", "DEV-2", 2, "OPEN", "DEV-1")

	top, results, err := Start(ctx, f.store, "DEV-2", "", []workspace.Repo{r}, StartOptions{})
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results[0].Err)
	}
	if results[0].StackedOn != "DEV-1" || !strings.Contains(results[0].Warning, "no change tracks") {
		t.Errorf("result %+v", results[0])
	}
	if l := top.Legs[0]; l.Base != "DEV-1" || l.BaseRef != "origin/DEV-1" {
		t.Errorf("leg on %s (%s)", l.Base, l.BaseRef)
	}
	if st, err := Snapshot(ctx, top, false)[0].Status, error(nil); err != nil || st.Ahead != 1 {
		t.Errorf("ahead of its base by %d, want 1", st.Ahead)
	}

	if _, _, err := Start(ctx, f.store, "DEV-1", "", []workspace.Repo{r}, StartOptions{}); err != nil {
		t.Fatal(err)
	}
	top, _ = f.store.Load("DEV-2")
	if top.Parent != "DEV-1" {
		t.Errorf("DEV-2 wasn't linked under DEV-1: parent %q", top.Parent)
	}
}

func TestStackedPartsHoldTrainCleanAndPRs(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	part, _, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl := &part.Legs[0]
	f.commit(*pl, "part.txt", "part")
	g, _ := BuildGraph(part)
	run(t, proto.Dir(), "git", "push", "--quiet", "origin", "--delete", "DEV-1")
	if plans := PlanPRs(ctx, part, g, PROptions{}); plans[0].Err == nil || !strings.Contains(plans[0].Err.Error(), "publish the part it's stacked on first") {
		t.Errorf("planned a PR into a base GitHub lacks: %+v", plans[0])
	}

	f.prOn("proto", "DEV-1-2", 7, "OPEN", "DEV-1")
	f.prOn("proto", "7", 7, "OPEN", "DEV-1")

	tc := TrainPreflight(ctx, part, g)
	if len(tc) != 1 || !slices.ContainsFunc(tc[0].Problems, func(p string) bool { return strings.HasPrefix(p, "stacked on DEV-1") }) {
		t.Errorf("train let a part still on its parent through: %+v", tc)
	}

	f.prOn("proto", "DEV-1", 1, "MERGED", "main")
	f.prOn("api", "DEV-1", 2, "MERGED", "main")
	cands, _ := CleanCandidates(ctx, f.store)
	for _, cc := range cands {
		if cc.Change.ID == "DEV-1" && (cc.Ready || !strings.Contains(cc.Reason, "DEV-1-2 still stacked on it")) {
			t.Errorf("DEV-1 cleanable under its part: %+v", cc)
		}
	}
	if cc, _ := DiscardCandidate(ctx, f.store, "DEV-1"); !slices.ContainsFunc(cc.Warnings, func(w string) bool { return strings.Contains(w, "DEV-1-2 is stacked on") }) {
		t.Errorf("discard didn't warn: %+v", cc.Warnings)
	}

	run(t, proto.Dir(), "git", "push", "--quiet", "origin", "DEV-1")
	proto.PR = 6
	plans := PlanPRs(ctx, part, g, PROptions{})
	PublishPRs(ctx, part, plans, "DEV-1: Retries", PROptions{Stack: []*change.Change{c, part}})
	linked, _ := os.ReadFile(filepath.Join(f.ghDir, "linked"))
	if plans[0].Err != nil || string(linked) != "proto stack link 6 7\n" {
		t.Errorf("not linked into a GitHub stack: %v %q", plans[0].Err, linked)
	}

	pl.PR, pl.Base, pl.BaseRef = 0, "main", "origin/main"
	plans = PlanPRs(ctx, part, g, PROptions{})
	if !strings.Contains(plans[0].Note, "retarget it from DEV-1 to main") {
		t.Errorf("plan note %q", plans[0].Note)
	}
	PublishPRs(ctx, part, plans, "DEV-1: Retries", PROptions{})
	edited, _ := os.ReadFile(filepath.Join(f.ghDir, "edited"))
	if plans[0].Err != nil || !strings.Contains(string(edited), "proto pr edit 7 --base main") {
		t.Errorf("not retargeted: %v %q", plans[0].Err, edited)
	}
}

func TestCleanTakesAWholeMergedStackInOnePass(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	part, _, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl := &part.Legs[0]
	f.commit(*pl, "part.txt", "part")
	run(t, pl.Dir(), "git", "push", "--quiet", "-u", "origin", "DEV-1-2")
	merged := func(repo, branch, dir string) {
		sha := run(t, dir, "git", "rev-parse", "refs/heads/"+branch)
		json := fmt.Sprintf(`{"number":1,"url":"u","state":"MERGED","body":"","isDraft":false,"reviewDecision":"APPROVED","headRefOid":"%s","baseRefName":"main","statusCheckRollup":[],"mergeCommit":{"oid":"%s"}}`, sha, sha)
		write(t, filepath.Join(f.ghDir, repo+"."+branch+".json"), json, 0o644)
	}
	api, _ := c.Leg("api")
	merged("proto", "DEV-1", proto.Dir())
	merged("api", "DEV-1", api.Dir())
	merged("proto", "DEV-1-2", pl.Dir())

	cands, err := CleanCandidates(ctx, f.store, "DEV-1")
	if err != nil || len(cands) != 2 {
		t.Fatalf("candidates %d, %v", len(cands), err)
	}
	for _, cc := range cands {
		if !cc.Ready {
			t.Fatalf("%s not ready: %s", cc.Change.ID, cc.Reason)
		}
		for _, sw := range cc.Switches {
			if sw.Base != "main" {
				t.Errorf("%s switches %s to %s, a branch this cleanup deletes", cc.Change.ID, sw.Repo, sw.Base)
			}
		}
	}
	for _, cc := range cands {
		if err := Clean(ctx, cc); err != nil {
			t.Fatalf("clean %s: %v", cc.Change.ID, err)
		}
	}
	if f.store.Exists("DEV-1") || f.store.Exists("DEV-1-2") {
		t.Error("a part of the stack is left")
	}
	if cur := run(t, proto.Source, "git", "branch", "--show-current"); cur != "main" {
		t.Errorf("proto on %q", cur)
	}
}

func TestRebaseDirLeavesAWorktreeOnAnotherBranchAlone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	run(t, proto.Dir(), "git", "switch", "--quiet", "main")
	wt := filepath.Join(t.TempDir(), "wt")
	run(t, proto.Source, "git", "worktree", "add", "--quiet", "-b", "experiment", wt)
	l := change.Leg{Repo: proto.Repo, Source: proto.Source, Worktree: wt}
	work, done, err := rebaseDir(ctx, &l, "DEV-1")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if work == wt {
		t.Fatal("rebase would run in a worktree that has experiment checked out")
	}
	if cur := run(t, work, "git", "branch", "--show-current"); cur != "DEV-1" {
		t.Errorf("rebase dir on %q", cur)
	}
}

func TestStartIgnoresAnUnreadableChange(t *testing.T) {
	f := newFixture(t)
	f.change()
	write(t, filepath.Join(f.store.Home, "BROKEN", "change.json"), "{not json", 0o644)
	r := f.repo("web", "")
	c, results, err := Start(context.Background(), f.store, "DEV-2", "", []workspace.Repo{r}, StartOptions{})
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results[0].Err)
	}
	if !f.store.Exists(c.ID) {
		t.Error("DEV-2 wasn't saved")
	}
}

func TestCleanCandidatesSkipsAnUnreadableChange(t *testing.T) {
	f := newFixture(t)
	f.change()
	write(t, filepath.Join(f.store.Home, "BROKEN", "change.json"), "{not json", 0o644)
	cands, err := CleanCandidates(context.Background(), f.store)
	if err != nil || len(cands) != 1 || cands[0].Change.ID != "DEV-1" {
		t.Fatalf("CleanCandidates = %+v, %v", cands, err)
	}
}

func TestStartAddsAWorktreeToALegacyWorktreeChange(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c, _, err := Start(ctx, f.store, "DEV-3", "", []workspace.Repo{f.repo("proto", "")}, StartOptions{Worktrees: true})
	if err != nil {
		t.Fatal(err)
	}
	// Changes from before the flag have only worktree legs.
	if err := f.store.Update(c.ID, func(n *change.Change) { n.Worktrees = false }); err != nil {
		t.Fatal(err)
	}
	c, results, err := Start(ctx, f.store, "DEV-3", "", []workspace.Repo{f.repo("api", "")}, StartOptions{})
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results[0].Err)
	}
	if l, _ := c.Leg("api"); l.Worktree == "" {
		t.Errorf("api added as a branch leg: %+v", l)
	}
}

func TestMoveUpConflictLeavesThePartUnchanged(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	part, _, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl := &part.Legs[0]
	f.commit(*pl, "work.txt", "part")
	run(t, pl.Dir(), "git", "push", "--quiet", "-u", "origin", "DEV-1-2")
	before := run(t, pl.Dir(), "git", "rev-parse", "DEV-1-2")

	run(t, proto.Dir(), "git", "switch", "--quiet", "main")
	run(t, proto.Dir(), "git", "merge", "--quiet", "--squash", "DEV-1")
	run(t, proto.Dir(), "git", "commit", "--quiet", "-m", "DEV-1 squashed")
	write(t, filepath.Join(proto.Dir(), "work.txt"), "main", 0o644)
	run(t, proto.Dir(), "git", "commit", "--quiet", "-am", "main edits work.txt")
	run(t, proto.Dir(), "git", "push", "--quiet", "origin", "main")
	f.prOn("proto", "DEV-1", 6, "MERGED", "main")
	run(t, proto.Dir(), "git", "switch", "--quiet", "DEV-1-2")

	moved := MoveUp(ctx, part, []*change.Change{c}, false)
	if len(moved) != 1 || moved[0].Moved || !strings.Contains(moved[0].Message, "conflict") {
		t.Fatalf("move: %+v", moved)
	}
	if after := run(t, pl.Dir(), "git", "rev-parse", "DEV-1-2"); after != before {
		t.Errorf("branch moved from %s to %s", before, after)
	}
	if st := run(t, pl.Dir(), "git", "status", "--porcelain"); st != "" {
		t.Errorf("rebase left behind:\n%s", st)
	}
	if pl.Base != "DEV-1" {
		t.Errorf("base now %s", pl.Base)
	}

	// Uncommitted work would stop a second attempt early, so the conflict message shows it wasn't retried.
	write(t, filepath.Join(pl.Dir(), "work.txt"), "edited", 0o644)
	if again := MoveUp(ctx, part, []*change.Change{c}, false); len(again) != 1 || !strings.Contains(again[0].Message, "conflict") {
		t.Errorf("background retry of the same conflict: %+v", again)
	}
	if again := MoveUp(ctx, part, []*change.Change{c}, true); len(again) != 1 || !strings.Contains(again[0].Message, "uncommitted") {
		t.Errorf("a sync asked for should try again: %+v", again)
	}
}

func TestMoveUpRecordsAPartAlreadyRebasedByHand(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	part, _, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl := &part.Legs[0]
	f.commit(*pl, "part.txt", "part")

	run(t, proto.Dir(), "git", "switch", "--quiet", "main")
	run(t, proto.Dir(), "git", "merge", "--quiet", "--squash", "DEV-1")
	run(t, proto.Dir(), "git", "commit", "--quiet", "-m", "DEV-1 squashed")
	write(t, filepath.Join(proto.Dir(), "work.txt"), "main", 0o644)
	run(t, proto.Dir(), "git", "commit", "--quiet", "-am", "main edits work.txt")
	run(t, proto.Dir(), "git", "push", "--quiet", "origin", "main")
	f.prOn("proto", "DEV-1", 6, "MERGED", "main")
	run(t, proto.Dir(), "git", "switch", "--quiet", "DEV-1-2")
	run(t, proto.Dir(), "git", "rebase", "--quiet", "--onto", "origin/main", "DEV-1")
	run(t, pl.Dir(), "git", "push", "--quiet", "-u", "origin", "DEV-1-2")
	before := run(t, pl.Dir(), "git", "rev-parse", "DEV-1-2")

	moved := MoveUp(ctx, part, []*change.Change{c}, false)
	if len(moved) != 1 || !moved[0].Moved || moved[0].Err != nil || !strings.Contains(moved[0].Message, "already on main") {
		t.Fatalf("move: %+v", moved)
	}
	if pl.Base != "main" || pl.BaseRef != "origin/main" {
		t.Errorf("leg now on %s (%s)", pl.Base, pl.BaseRef)
	}
	if after := run(t, pl.Dir(), "git", "rev-parse", "DEV-1-2"); after != before {
		t.Errorf("branch rewritten from %s to %s", before, after)
	}
}

func TestMoveUpRebasesAPartWhoseNewBaseHasNotTakenTheMerge(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	part, _, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl := &part.Legs[0]
	f.commit(*pl, "part.txt", "part")
	// GitHub reports the merge, but main here doesn't have it yet, so main is still an ancestor of the part.
	f.prOn("proto", "DEV-1", 6, "MERGED", "main")

	moved := MoveUp(ctx, part, []*change.Change{c}, false)
	if len(moved) != 1 || !moved[0].Moved || strings.Contains(moved[0].Message, "already on") {
		t.Fatalf("move: %+v", moved)
	}
	if n := run(t, pl.Dir(), "git", "rev-list", "--count", "origin/main..DEV-1-2"); n != "1" {
		t.Errorf("part holds %s commits past main, want only its own", n)
	}
}

func TestMoveUpRetriesARebaseThatFailedWithoutAConflict(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	part, _, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl := &part.Legs[0]
	f.commit(*pl, "part.txt", "part")
	f.prOn("proto", "DEV-1", 6, "MERGED", "main")
	lock := filepath.Join(pl.Dir(), ".git", "index.lock")
	write(t, lock, "", 0o644)

	if moved := MoveUp(ctx, part, []*change.Change{c}, false); moved[0].Moved || strings.Contains(moved[0].Message, "conflict") {
		t.Fatalf("move with a held lock: %+v", moved)
	}
	os.Remove(lock)
	if moved := MoveUp(ctx, part, []*change.Change{c}, false); !moved[0].Moved {
		t.Errorf("not retried once the lock went: %+v", moved)
	}
}

func TestPartNamedAfterAnotherChangeIsRefused(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	repos := []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}
	if _, _, err := Start(ctx, f.store, "DEV-9", "Other", repos, StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Start(ctx, f.store, "DEV-9", "", repos, StartOptions{Parent: c.ID}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("stacking onto an existing change: %v", err)
	}
	other, _ := f.store.Load("DEV-9")
	if other.Title != "Other" || other.Parent != "" || len(other.Legs) != 1 {
		t.Errorf("DEV-9 was changed: %+v", other)
	}
}

func TestSnapshotForecastsConflictsWithANewerBase(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	proto, _ := c.Leg("proto")
	part, results, err := Start(ctx, f.store, "DEV-1-2", "", []workspace.Repo{{Name: proto.Repo, Path: proto.Source}}, StartOptions{Parent: c.ID})
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results[0].Err)
	}
	pl := part.Legs[0]
	f.commit(pl, "shared.txt", "part")
	if s := Snapshot(ctx, part, false)[0]; s.Status.Behind != 0 || s.Conflicts != nil {
		t.Fatalf("up to date: behind %d, conflicts %v", s.Status.Behind, s.Conflicts)
	}
	run(t, pl.Dir(), "git", "switch", "--quiet", "DEV-1")
	f.commit(*proto, "shared.txt", "parent")
	run(t, pl.Dir(), "git", "switch", "--quiet", "DEV-1-2")
	if s := Snapshot(ctx, part, false)[0]; s.Status.Behind != 1 || !slices.Equal(s.Conflicts, []string{"shared.txt"}) {
		t.Fatalf("behind %d, conflicts %v, want 1 and shared.txt", s.Status.Behind, s.Conflicts)
	}
}
