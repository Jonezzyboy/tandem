package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
)

func (a *App) poll(ctx context.Context) {
	go a.refreshAll()
	local := time.NewTicker(localEvery)
	remote := time.NewTicker(remoteEvery)
	all := time.NewTicker(allEvery)
	defer local.Stop()
	defer remote.Stop()
	defer all.Stop()
	var lastLocal time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-local.C:
			a.mu.Lock()
			id, active := a.focus, a.active
			a.mu.Unlock()
			// Regaining focus refreshes at once, so an unfocused window polls git less often.
			if id != "" && (active || time.Since(lastLocal) >= idleLocalEvery) {
				lastLocal = time.Now()
				go a.refresh(id, false)
			}
			if id != "" && a.ciRunning(id) {
				go a.refresh(id, true)
			}
		case <-remote.C:
			if id := a.focused(); id != "" {
				go a.refresh(id, true)
			}
		case <-all.C:
			go a.refreshAll()
		}
	}
}

func (a *App) refreshAll() {
	all, err := a.store.List()
	if err == nil {
		a.forgetGone(all)
	} else if !notGranted(err) {
		a.emit("error", err.Error())
	}
	// Each refresh runs gh per leg; all at once trips GitHub's secondary rate limit.
	sem := make(chan struct{}, 6)
	ctx := gh.Prefetch(a.ctx, prURLs(all))
	var wg sync.WaitGroup
	a.mu.Lock()
	views := maps.Clone(a.views)
	a.mu.Unlock()
	for _, c := range all {
		// A merged PR can't change; opening the change still refreshes it.
		if v, ok := views[c.ID]; ok && allMerged(v) {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			a.refreshFrom(ctx, c.ID, true)
		})
	}
	wg.Go(func() { a.fetchInbox() })
	wg.Wait()
}

// forgetGone drops views of changes removed outside the app, as by td clean,
// so a change started again under the ID doesn't inherit the old view.
func (a *App) forgetGone(all []*change.Change) {
	a.mu.Lock()
	gone := slices.DeleteFunc(slices.Collect(maps.Keys(a.views)), func(id string) bool {
		return slices.ContainsFunc(all, func(c *change.Change) bool { return c.ID == id })
	})
	a.mu.Unlock()
	for _, id := range gone {
		a.forget(id)
	}
}

// ciRunning reports whether id's last view has an open PR with checks still
// running and is older than ciEvery, so CI that finishes shows sooner than
// remoteEvery. It's false during a GitHub refresh, which asking again would repeat.
func (a *App) ciRunning(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, reading := a.inflight[id+":remote"]; reading || time.Since(a.remoteAt[id]) < ciEvery {
		return false
	}
	return slices.ContainsFunc(a.views[id].Legs, func(l core.LegView) bool {
		return l.PR != nil && l.PR.State == "OPEN" && l.PR.Pending > 0
	})
}

func (a *App) focused() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.focus
}

// begin claims key so the same refresh never runs twice at once. A refresh
// asked for while one runs makes that one go again, since it may have read
// state from before the action that asked.
func (a *App) begin(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, running := a.inflight[key]; running {
		a.inflight[key] = true
		return false
	}
	a.inflight[key] = false
	return true
}

// end releases key, or reports that its refresh should run again.
func (a *App) end(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.inflight[key] {
		a.inflight[key] = false
		return true
	}
	delete(a.inflight, key)
	return false
}

func (a *App) refresh(id string, remote bool) {
	a.refreshFrom(a.ctx, id, remote)
}

// refreshFrom refreshes id under base, which may carry prefetched PRs. A rerun
// asked for meanwhile follows an action, so it reads GitHub afresh.
func (a *App) refreshFrom(base context.Context, id string, remote bool) {
	key := id + ":local"
	if remote {
		key = id + ":remote"
	}
	if !a.begin(key) {
		return
	}
	for again := true; again; again = a.end(key) {
		// A change cleaned while a refresh was queued is simply gone.
		if _, err := a.buildView(base, id, remote); err != nil && !errors.Is(err, fs.ErrNotExist) {
			a.emit("error", err.Error())
		}
		base = a.ctx
	}
}

func (a *App) buildView(base context.Context, id string, remote bool) (core.ChangeView, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(base, refreshTimeout)
	defer cancel()
	if remote {
		ctx = a.prefetch(ctx, id)
		a.moveUp(ctx, id)
	}
	c, err := a.store.Load(id)
	if err != nil {
		return core.ChangeView{}, err
	}
	g, graphErr := core.BuildGraph(c)
	states := core.Snapshot(ctx, c, remote)
	if remote {
		if err := a.savePRs(id, c); err != nil {
			return core.ChangeView{}, err
		}
	}
	v := core.BuildView(c, g, graphErr, states, remote)
	all, _ := a.store.List()
	v.Stack = core.StackEntries(all, c)
	if c.Parent != "" {
		ancestors := core.Ancestors(a.store, c)
		for i, lv := range v.Legs {
			if at := slices.IndexFunc(ancestors, func(p *change.Change) bool { return p.HasBranch(lv.Base) }); at >= 0 {
				v.Legs[i].ParentPart = ancestors[at].ID
			}
		}
	}
	a.mu.Lock()
	prev, had := a.views[id]
	a.mu.Unlock()
	if !remote && had {
		v = core.MergeLocal(prev, v)
	}
	if remote && had {
		keepPRs(prev, &v)
	}
	if graphErr == nil {
		core.MergedPins(ctx, c, g, &v)
		if a.goUp(ctx, id, c, &v) {
			core.MergedPins(ctx, c, g, &v)
		}
		a.pinErrors(id, &v)
	}

	a.mu.Lock()
	// A view built while the change was cleaned up mustn't bring it back.
	if !a.store.Exists(id) {
		a.mu.Unlock()
		return v, nil
	}
	if !remote && a.remoteAt[id].After(start) {
		// A remote refresh wrote meanwhile, so this local view is older than it.
		v = a.views[id]
		a.mu.Unlock()
		return v, nil
	}
	changed := !had || !sameView(prev, v)
	a.views[id] = v
	if remote {
		a.remoteAt[id] = time.Now()
	}
	_, training := a.trains[id]
	a.mu.Unlock()
	if remote && had {
		notes := changeNotes(prev, v)
		for _, n := range notes {
			tone := "muted"
			if strings.Contains(n.Body, "failing") || strings.Contains(n.Body, "changes requested") {
				tone = "warn"
			} else if n.Kind != notifyCI || strings.Contains(n.Body, "passed") {
				tone = "ok"
			}
			a.activity(id, n.Body, tone)
		}
		if training {
			// The train reports its own merges.
			notes = slices.DeleteFunc(notes, func(n Note) bool { return n.Kind == notifyMerged })
		}
		a.notify(notes...)
	}

	if changed {
		a.persist(v)
		a.emit("change", v)
		a.emit("changes", a.summaries(all))
	}
	return v, nil
}

// prefetch reads the PRs of id and its ancestors in one go, unless ctx holds
// PRs read since id's last GitHub refresh, which an action may have changed.
func (a *App) prefetch(ctx context.Context, id string) context.Context {
	a.mu.Lock()
	last := a.remoteAt[id]
	a.mu.Unlock()
	if at, ok := gh.PrefetchedAt(ctx); ok && at.After(last) {
		return ctx
	}
	c, err := a.store.Load(id)
	if err != nil {
		return ctx
	}
	return gh.Prefetch(ctx, prURLs(append(core.Ancestors(a.store, c), c)))
}

func prURLs(cs []*change.Change) []string {
	var out []string
	for _, c := range cs {
		for _, l := range c.Legs {
			if l.PRURL != "" {
				out = append(out, l.PRURL)
			}
		}
	}
	return out
}

// keepPRs gives legs whose PR GitHub failed to return the PR the last view had,
// so a change made meanwhile is still noticed against it on the next good read.
func keepPRs(prev core.ChangeView, v *core.ChangeView) {
	for i, l := range v.Legs {
		if l.PR != nil || l.PRError == "" {
			continue
		}
		if j := slices.IndexFunc(prev.Legs, func(p core.LegView) bool { return p.Repo == l.Repo }); j >= 0 {
			v.Legs[i].PR = prev.Legs[j].PR
		}
	}
}

// savePRs copies the PR numbers a refresh found onto the change as saved now,
// so an edit made while GitHub was asked isn't overwritten. While an operation
// or train holds the change it skips, and a later refresh saves them.
func (a *App) savePRs(id string, found *change.Change) error {
	unlock, err := a.claim(id, background)
	if err != nil {
		return nil
	}
	defer unlock()
	return a.store.SavePRs(found)
}

// goUp runs go get for pins whose upstream has merged, leaving go.mod and
// go.sum for the user to commit. It skips legs off their branch or with
// go.mod/go.sum edits of their own, and anything while an operation or train
// holds the change or checks run.
func (a *App) goUp(ctx context.Context, id string, c *change.Change, v *core.ChangeView) bool {
	if sandboxed() {
		return false
	}
	pending := func(lv core.LegView) bool {
		return lv.OnBranch && slices.ContainsFunc(lv.Pins, func(p core.PinView) bool { return !p.Applied })
	}
	if !slices.ContainsFunc(v.Legs, pending) {
		return false
	}
	unlock, err := a.claim(id, background)
	if err != nil {
		return false
	}
	defer unlock()
	if a.isChecking(id) {
		return false
	}
	ran := false
	for _, lv := range v.Legs {
		l, err := c.Leg(lv.Repo)
		if err != nil || !lv.OnBranch {
			continue
		}
		// Decided before any go get, so the first pin's edit doesn't block a second in the same go.mod.
		clean := map[string]bool{}
		for _, p := range lv.Pins {
			if _, ok := clean[p.Dir]; !ok {
				clean[p.Dir] = core.ManifestsClean(ctx, l, p.Dir)
			}
			clean[p.Dir] = clean[p.Dir] || p.Applied
		}
		for _, p := range lv.Pins {
			key := goupKey(id, lv.Repo, p)
			a.mu.Lock()
			_, tried := a.goup[key]
			a.mu.Unlock()
			if p.Applied || tried || !clean[p.Dir] {
				continue
			}
			_, _, err := core.PinTo(ctx, c, l, p.Dir, p.Module, p.Rev, false, "")
			if ctx.Err() != nil {
				// Cut off by the refresh's deadline, so the next refresh tries it again.
				return ran
			}
			msg := ""
			if err != nil {
				msg = core.FirstLine(err.Error())
				a.activity(id, lv.Name+": "+msg, "warn")
			} else {
				a.activity(id, fmt.Sprintf("%s: %s merged, so %s is now at %s (uncommitted)", lv.Name, p.Upstream, p.Module, core.ShortSHA(p.Rev)), "ok")
				a.notify(Note{Kind: notifyPins, Change: id, Body: fmt.Sprintf("%s merged, so %s now requires it. Commit & push to update the PR.", p.Upstream, lv.Name)})
			}
			a.mu.Lock()
			a.goup[key] = msg
			a.mu.Unlock()
			ran = true
		}
	}
	return ran
}

// moveUp moves a part's legs off its parent once the parent's PRs merge,
// reporting each outcome once. It skips while an operation or train holds the
// change or checks run.
func (a *App) moveUp(ctx context.Context, id string) {
	// The PR lookups run unlocked, so a user action isn't refused as busy meanwhile.
	if c, err := a.store.Load(id); err != nil || c.Parent == "" || !core.CanMoveUp(ctx, c, core.Ancestors(a.store, c)) {
		return
	}
	unlock, err := a.claim(id, background)
	if err != nil {
		return
	}
	defer unlock()
	if a.isChecking(id) {
		return
	}
	c, err := a.store.Load(id)
	if err != nil || c.Parent == "" {
		return
	}
	moves := core.MoveUp(ctx, c, core.Ancestors(a.store, c), false)
	if err := a.saveMoves(id, moves); err != nil {
		a.activity(id, err.Error(), "warn")
		return
	}
	for _, m := range moves {
		msg, tone := m.Message, "ok"
		switch {
		case m.Err != nil:
			msg, tone = core.FirstLine(m.Err.Error()), "warn"
		case !m.Moved:
			tone = "warn"
		}
		key := strings.Join([]string{"move", id, m.Leg.Repo, msg}, "|")
		a.mu.Lock()
		_, told := a.goup[key]
		a.goup[key] = msg
		a.mu.Unlock()
		if told {
			continue
		}
		a.activity(id, fmt.Sprintf("%s: %s merged, %s", m.Leg.Name(), c.Parent, msg), tone)
		if m.Moved {
			a.notify(Note{Kind: notifyMerged, Change: id, Body: fmt.Sprintf("%s merged, so %s's %s moved onto %s.", c.Parent, id, m.Leg.Name(), m.To)})
		}
	}
}

// saveMoves writes the new bases of moved legs onto the change as saved now.
func (a *App) saveMoves(id string, moves []core.MoveResult) error {
	if !slices.ContainsFunc(moves, func(m core.MoveResult) bool { return m.Moved }) {
		return nil
	}
	return a.store.Update(id, func(n *change.Change) {
		for _, m := range moves {
			if l, err := n.Leg(m.Leg.Repo); m.Moved && err == nil {
				l.Base, l.BaseRef = m.Leg.Base, m.Leg.BaseRef
			}
		}
	})
}

func goupKey(id, repo string, p core.PinView) string {
	return strings.Join([]string{id, repo, p.Dir, p.Module, p.Rev}, "|")
}

func (a *App) pinErrors(id string, v *core.ChangeView) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range v.Legs {
		for j := range v.Legs[i].Pins {
			p := &v.Legs[i].Pins[j]
			if !p.Applied {
				p.Error = a.goup[goupKey(id, v.Legs[i].Repo, *p)]
			}
		}
	}
}

type ActivityUpdate struct {
	Change string `json:"change"`
	Text   string `json:"text"`
	Tone   string `json:"tone"`
}

func (a *App) activity(id, text, tone string) {
	a.Record(id, text, tone)
	a.emit("activity", ActivityUpdate{Change: id, Text: text, Tone: tone})
}

func sameView(x, y core.ChangeView) bool {
	x.CheckedAt, y.CheckedAt = time.Time{}, time.Time{}
	bx, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return string(bx) == string(by)
}

func (a *App) persist(v core.ChangeView) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	change.WriteFile(filepath.Join(a.store.Dir(v.ID), viewFile), data)
}
