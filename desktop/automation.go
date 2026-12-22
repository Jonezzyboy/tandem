package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/graph"
	"github.com/jonezzyboy/tandem/internal/triage"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

type PinItem struct {
	Leg     string `json:"leg"`
	Module  string `json:"module"`
	Rev     string `json:"rev"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// Pin re-points downstream Go legs at their upstream's merge commit (or pushed
// HEAD before it merges), commits and pushes.
func (a *App) Pin(id string) ([]PinItem, error) {
	if err := needToolchain("Pinning Go modules", "td pin"); err != nil {
		return nil, err
	}
	unlock, err := a.claimFiles(id, "pinning Go modules")
	if err != nil {
		return nil, err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	g, err := core.BuildGraph(c)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	out := []PinItem{}
	for _, r := range core.Pin(ctx, c, g, true, true) {
		it := PinItem{Leg: r.Downstream.Name(), Module: r.Module, Rev: r.Rev}
		switch {
		case r.Skipped != "":
			it.Status, it.Message = "skipped", r.Skipped
		case r.Err != nil:
			it.Status, it.Message = "failed", core.FirstLine(r.Err.Error())
		case !r.Changed:
			it.Status, it.Message = "already", "already at "+core.ShortSHA(r.Rev)
		default:
			it.Status, it.Message = "pinned", "pinned to "+core.ShortSHA(r.Rev)+", pushed"
			if r.Merged {
				it.Message = "pinned to merged " + core.ShortSHA(r.Rev) + ", pushed"
			}
		}
		out = append(out, it)
	}
	go a.refresh(id, false)
	return out, nil
}

// CommitPins commits and pushes the go.mod/go.sum updates for merged upstreams
// in every leg that has them, running any go get still outstanding first.
func (a *App) CommitPins(id string) ([]LegResult, error) {
	if err := needToolchain("Committing pins", "td pin"); err != nil {
		return nil, err
	}
	unlock, err := a.claimFiles(id, "committing pins")
	if err != nil {
		return nil, err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	v, err := a.buildView(a.ctx, id, false)
	if err != nil {
		return nil, err
	}
	out := []LegResult{}
	for _, lv := range v.Legs {
		if len(lv.Pins) == 0 {
			continue
		}
		l, err := c.Leg(lv.Repo)
		if err != nil {
			return nil, err
		}
		mods := make([]string, len(lv.Pins))
		for i, p := range lv.Pins {
			mods[i] = p.Module
		}
		r := LegResult{Leg: lv.Name, OK: true, Message: "committed and pushed " + strings.Join(mods, ", ")}
		ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
		if err := core.CommitPins(ctx, c, l, lv.Pins); err != nil {
			r.OK, r.Message = false, core.FirstLine(err.Error())
		}
		cancel()
		out = append(out, r)
	}
	go a.refresh(id, true)
	return out, nil
}

type TrainLeg struct {
	Repo     string   `json:"repo"`
	Name     string   `json:"name"`
	Level    int      `json:"level"`
	PR       int      `json:"pr"`
	URL      string   `json:"url"`
	Merged   bool     `json:"merged"`
	Problems []string `json:"problems"`
}

type TrainPlan struct {
	Legs    []TrainLeg `json:"legs"`
	ToMerge int        `json:"toMerge"`
	Blocked int        `json:"blocked"`
	Running bool       `json:"running"`
}

func (a *App) TrainPlan(id string) (TrainPlan, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return TrainPlan{}, err
	}
	g, err := core.BuildGraph(c)
	if err != nil {
		return TrainPlan{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	p := TrainPlan{Legs: []TrainLeg{}}
	pinErr := needToolchain("Pinning Go modules as upstreams merge", "td merge "+id)
	for _, tc := range core.TrainPreflight(ctx, c, g) {
		tl := TrainLeg{Repo: tc.Leg.Repo, Name: tc.Leg.Name(), Level: tc.Level, Merged: tc.Merged, Problems: tc.Problems}
		if pinErr != nil && !tc.Merged && slices.ContainsFunc(g.Edges, func(e graph.Edge) bool { return e.Kind == graph.Go && e.To == tc.Leg.Repo }) {
			tl.Problems = append(tl.Problems, pinErr.Error())
		}
		if tl.Problems == nil {
			tl.Problems = []string{}
		}
		if tc.PR != nil {
			tl.PR, tl.URL = tc.PR.Number, tc.PR.URL
		}
		switch {
		case len(tl.Problems) > 0:
			p.Blocked++
		case !tl.Merged:
			p.ToMerge++
		}
		p.Legs = append(p.Legs, tl)
	}
	a.mu.Lock()
	_, p.Running = a.trains[id]
	a.mu.Unlock()
	return p, nil
}

type TrainUpdate struct {
	Change string `json:"change"`
	core.TrainEvent
}

// StartTrain runs the merge train until it finishes, fails or is cancelled,
// streaming "train" events. Only one train runs per change.
func (a *App) StartTrain(id, method string) error {
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	a.mu.Lock()
	if _, running := a.trains[id]; running {
		a.mu.Unlock()
		return errors.New("a merge train is already running for " + id)
	}
	a.trains[id] = cancel
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.trains, id)
		a.mu.Unlock()
	}()

	unlock, err := a.claimFiles(id, "the merge train")
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	g, err := core.BuildGraph(c)
	if err != nil {
		return err
	}
	// The train pins downstream Go modules with go get as their upstreams merge.
	if hasGoEdges(g) {
		if err := needToolchain("This merge train", "td merge "+id); err != nil {
			return err
		}
	}
	o := core.TrainOptions{Method: method, OnEvent: func(ev core.TrainEvent) {
		a.emit("train", TrainUpdate{Change: id, TrainEvent: ev})
	}}
	if t := a.Settings().Triage; t.Enabled {
		o.Triage, o.Retries = triage.New(t), t.Retries
	}
	err = core.RunTrain(ctx, c, g, o)
	if saveErr := a.store.SavePRs(c); saveErr != nil && err == nil {
		err = saveErr
	}
	// While the train is still registered, so its own merges aren't notified again.
	a.refresh(id, true)
	if errors.Is(err, context.Canceled) {
		return errors.New("train stopped; merged legs stay merged, and running it again carries on")
	}
	if err != nil {
		a.notify(Note{Kind: notifyTrain, Change: id, Title: "Merge train stopped · " + id, Body: core.FirstLine(err.Error())})
	} else {
		a.notify(Note{Kind: notifyTrain, Change: id, Title: "Merge train finished · " + id, Body: "Every leg has merged."})
		if rest := a.unmergedParts(id); len(rest) > 0 {
			a.activity(id, "Jira: the ticket stays put until the rest of the stack merges ("+strings.Join(rest, ", ")+")", "muted")
		} else {
			go a.moveTicket(id, a.Settings().Jira.OnMerged)
		}
	}
	return err
}

// unmergedParts lists the other parts of id's stack not yet seen fully merged.
func (a *App) unmergedParts(id string) []string {
	all, _ := a.store.List()
	i := slices.IndexFunc(all, func(c *change.Change) bool { return c.ID == id })
	if i < 0 {
		return nil
	}
	merged := map[string]bool{}
	for _, s := range a.Changes() {
		merged[s.ID] = s.Merged
	}
	var out []string
	for _, x := range core.Stack(all, all[i]) {
		if x.ID != id && !merged[x.ID] {
			out = append(out, x.ID)
		}
	}
	return out
}

func (a *App) CancelTrain(id string) {
	a.mu.Lock()
	cancel := a.trains[id]
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

type CleanItem struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Ready     bool     `json:"ready"`
	Reason    string   `json:"reason"`
	Switches  []string `json:"switches"`
	Worktrees []string `json:"worktrees"`
	Branches  []string `json:"branches"`
	Kept      []string `json:"kept"`
	Files     []string `json:"files"`
	Dir       string   `json:"dir"`
	Warnings  []string `json:"warnings"`
}

// CleanPlan lists every change with exactly what cleaning it would remove.
func (a *App) CleanPlan() ([]CleanItem, error) {
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	all, _ := a.store.List()
	cands, err := core.CleanCandidates(gh.Prefetch(ctx, prURLs(all)), a.store)
	if err != nil && !notGranted(err) {
		return nil, err
	}
	out := make([]CleanItem, 0, len(cands))
	for _, cc := range cands {
		out = append(out, cleanItem(cc))
	}
	return out, nil
}

func cleanItem(cc core.CleanCandidate) CleanItem {
	it := CleanItem{ID: cc.Change.ID, Title: cc.Change.Title, Ready: cc.Ready, Reason: cc.Reason, Dir: cc.Dir,
		Switches: []string{}, Worktrees: []string{}, Branches: []string{}, Kept: []string{}, Files: []string{}, Warnings: []string{}}
	for _, s := range cc.Switches {
		it.Switches = append(it.Switches, s.Source+" → "+s.Base)
	}
	for _, w := range cc.Worktrees {
		it.Worktrees = append(it.Worktrees, w.Path)
	}
	for _, b := range cc.Branches {
		it.Branches = append(it.Branches, b.Branch+" in "+b.Source)
	}
	for _, b := range cc.Kept {
		it.Kept = append(it.Kept, b.Branch+" in "+b.Source)
	}
	it.Files = append(it.Files, cc.Files...)
	it.Warnings = append(it.Warnings, cc.Warnings...)
	return it
}

type CleanResult struct {
	ID      string `json:"id"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// Clean removes the changes named in ids, re-checking each one first so that
// only a change still ready right now is touched.
func (a *App) Clean(ids []string) ([]CleanResult, error) {
	out := []CleanResult{}
	// No ids would mean every change to CleanCandidates.
	if len(ids) == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	cands, err := core.CleanCandidates(ctx, a.store, ids...)
	cancel()
	if err != nil {
		return nil, err
	}
	for _, cc := range cands {
		out = append(out, a.clean(cc, "cleaned"))
	}
	a.emit("changes", a.Changes())
	return out, nil
}

func (a *App) clean(cc core.CleanCandidate, done string) CleanResult {
	unlock, err := a.claimFiles(cc.Change.ID, "a cleanup")
	if err == nil {
		ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
		err = core.Clean(ctx, cc)
		cancel()
		unlock()
	}
	r := CleanResult{ID: cc.Change.ID, OK: err == nil, Message: done}
	if err != nil {
		r.Message = strings.ReplaceAll(err.Error(), "\n", "; ")
		return r
	}
	a.forget(cc.Change.ID)
	return r
}

// forget drops what the app holds in memory for a change that is gone.
func (a *App) forget(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.views, id)
	delete(a.remoteAt, id)
	maps.DeleteFunc(a.goup, func(k, _ string) bool {
		return strings.HasPrefix(k, id+"|") || strings.HasPrefix(k, "move|"+id+"|")
	})
	if a.focus == id {
		a.focus = ""
	}
}

// DiscardPlan lists what deleting change id now would remove, and the
// unlanded work that goes with it.
func (a *App) DiscardPlan(id string) (CleanItem, error) {
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	cc, err := core.DiscardCandidate(ctx, a.store, id)
	if err != nil {
		return CleanItem{}, err
	}
	a.mu.Lock()
	a.discards[id] = cc
	a.mu.Unlock()
	return cleanItem(cc), nil
}

// Discard deletes change id whether or not its work landed. It acts on the
// plan DiscardPlan showed, so a branch that gained commits since is kept.
func (a *App) Discard(id string) (CleanResult, error) {
	a.mu.Lock()
	cc, planned := a.discards[id]
	delete(a.discards, id)
	a.mu.Unlock()
	if !planned {
		ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
		var err error
		cc, err = core.DiscardCandidate(ctx, a.store, id)
		cancel()
		if err != nil {
			return CleanResult{}, err
		}
	}
	r := a.clean(cc, "deleted")
	a.emit("changes", a.Changes())
	return r, nil
}

// Switch checks out the change's branch in every leg (toBase: each leg's base
// branch), leaving legs with uncommitted work where they are.
func (a *App) Switch(id string, toBase bool) ([]LegResult, error) {
	unlock, err := a.claimFiles(id, "switching branches")
	if err != nil {
		return nil, err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	out := []LegResult{}
	for _, r := range core.Switch(ctx, c, toBase) {
		lr := LegResult{Leg: r.Leg.Name(), OK: r.Err == nil, Message: "on " + r.To}
		if r.Skipped {
			lr.Message = "worktree, always on " + r.To
		}
		if r.Err != nil {
			lr.Message = "stayed put: " + core.FirstLine(r.Err.Error())
		}
		out = append(out, lr)
	}
	go a.refreshAll()
	return out, nil
}

// AddRepos puts more repos into an existing change, each on its branch.
func (a *App) AddRepos(id string, repos []string, branches map[string]string) ([]StartItem, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	return a.Start(StartRequest{ID: c.ID, Repos: repos, Branches: branches})
}

// RepoBranches lists repo's local branches and origin's, by name.
func (a *App) RepoBranches(repo string) ([]string, error) {
	r, err := workspace.Resolve(a.codeRoots(), repo)
	if err != nil {
		return nil, err
	}
	out, err := gitx.Run(a.ctx, r.Path, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes/origin")
	if err != nil {
		return nil, err
	}
	names := []string{}
	for ref := range strings.Lines(out) {
		ref = strings.TrimSpace(ref)
		name := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/origin/")
		if name != "HEAD" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
}

// RemoveLeg takes a repo out of a change, leaving its branch in the repo.
func (a *App) RemoveLeg(id, leg string) (string, error) {
	unlock, err := a.claim(id, "removing a repo")
	if err != nil {
		return "", err
	}
	defer unlock()
	var msg string
	err = a.store.Edit(id, func(c *change.Change) error {
		l, err := c.RemoveLeg(leg)
		msg = l.Repo + " removed; branch " + c.BranchOf(&l) + " is left in " + l.Dir()
		return err
	})
	if err != nil {
		return "", err
	}
	a.emit("changes", a.Changes())
	go a.refresh(id, true)
	return msg, nil
}

// Unlink drops a declared merge-order edge.
func (a *App) Unlink(id, upstream, downstream string) error {
	unlock, err := a.claim(id, "unlinking repos")
	if err != nil {
		return err
	}
	defer unlock()
	err = a.store.Edit(id, func(c *change.Change) error {
		up, err := c.Leg(upstream)
		if err != nil {
			return err
		}
		down, err := c.Leg(downstream)
		if err != nil {
			return err
		}
		if !c.RemoveDeclared(change.Edge{From: up.Repo, To: down.Repo}) {
			return errors.New(up.Name() + " → " + down.Name() + " comes from a manifest, not a declaration")
		}
		return nil
	})
	if err != nil {
		return err
	}
	go a.refresh(id, false)
	return nil
}

// RerunFailed reruns the failed GitHub Actions jobs on a leg's PR, once per
// workflow run, and reports how many runs it restarted.
func (a *App) RerunFailed(id, leg string) (int, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return 0, err
	}
	l, err := c.Leg(leg)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	pr, err := core.ViewPR(ctx, c, l)
	if err != nil {
		return 0, err
	}
	if pr == nil {
		return 0, fmt.Errorf("%s has no PR", l.Name())
	}
	var runs []string
	for _, fc := range pr.Rollup().FailedChecks {
		if run, _, ok := gh.ActionsJob(fc.DetailsURL); ok && !slices.Contains(runs, run) {
			runs = append(runs, run)
		}
	}
	if len(runs) == 0 {
		return 0, fmt.Errorf("%s has no failed GitHub Actions jobs to rerun", l.Name())
	}
	n := 0
	var errs []error
	for _, run := range runs {
		if err := gh.RerunFailed(ctx, l.Dir(), run); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	if n > 0 {
		a.activity(id, fmt.Sprintf("%s: reran failed jobs in %d workflow run(s)", l.Name(), n), "muted")
		go a.refresh(id, true)
	}
	return n, errors.Join(errs...)
}

// FailedLog is the tail of a failing GitHub Actions job on a leg's PR, by the
// check's details URL.
func (a *App) FailedLog(id, leg, detailsURL string) (core.CILog, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return core.CILog{}, err
	}
	l, err := c.Leg(leg)
	if err != nil {
		return core.CILog{}, err
	}
	_, job, ok := gh.ActionsJob(detailsURL)
	if !ok {
		return core.CILog{}, errors.New("not a GitHub Actions job")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	raw, err := gh.FailedLog(ctx, l.Dir(), job)
	if err != nil {
		return core.CILog{}, err
	}
	return core.TailFailedLog(raw, 40), nil
}
