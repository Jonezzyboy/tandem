package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

const syncUndoFile = "sync-undo.json"

type SyncPreview struct {
	Leg       string          `json:"leg"`
	Commands  []string        `json:"commands"`
	Skip      string          `json:"skip"`
	Conflicts []core.Conflict `json:"conflicts"`
}

// SyncPlan fetches every leg and lists the git commands Sync would then run.
func (a *App) SyncPlan(id string) ([]SyncPreview, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	g, _ := core.BuildGraph(c)
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	steps := core.PlanSync(ctx, c, core.OrderedLegs(c, g.Levels))
	out := make([]SyncPreview, len(steps))
	for i, s := range steps {
		out[i] = SyncPreview{Leg: s.Leg.Name(), Commands: s.Commands, Skip: s.Skip, Conflicts: s.Conflicts}
	}
	return out, nil
}

// rebased is one leg's commit before and after a sync's rebase.
type rebased struct {
	Leg    string `json:"leg"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type syncUndo struct {
	At   time.Time `json:"at"`
	Legs []rebased `json:"legs"`
}

func (a *App) saveSyncUndo(id string, results []core.SyncResult) {
	u := syncUndo{At: time.Now()}
	for _, r := range results {
		if r.Before != "" && r.After != "" && r.Before != r.After {
			u.Legs = append(u.Legs, rebased{Leg: r.Leg.Name(), Before: r.Before, After: r.After})
		}
	}
	// A sync that rebased nothing leaves the last one's undo in place.
	if len(u.Legs) == 0 {
		return
	}
	a.writeSyncUndo(id, u)
}

func (a *App) writeSyncUndo(id string, u syncUndo) {
	if data, err := json.Marshal(u); err == nil {
		change.WriteFile(filepath.Join(a.store.Dir(id), syncUndoFile), data)
	}
}

func (a *App) dropSyncUndo(id string) {
	os.Remove(filepath.Join(a.store.Dir(id), syncUndoFile))
}

// CanUndoSync reports which legs the last sync rebased, while it can still be
// undone: until a publish pushes every leg.
func (a *App) CanUndoSync(id string) []string {
	var u syncUndo
	data, err := os.ReadFile(filepath.Join(a.store.Dir(id), syncUndoFile))
	if err != nil || json.Unmarshal(data, &u) != nil {
		return []string{}
	}
	out := make([]string, len(u.Legs))
	for i, l := range u.Legs {
		out[i] = l.Leg
	}
	return out
}

// UndoSync puts each leg the last sync rebased back on its old commit, with
// git reset --keep so nothing uncommitted is lost. A leg that has moved on
// since, by a new commit or a switch, is left alone.
func (a *App) UndoSync(id string) ([]LegResult, error) {
	unlock, err := a.claimFiles(id, "undoing a sync")
	if err != nil {
		return nil, err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	var u syncUndo
	data, err := os.ReadFile(filepath.Join(a.store.Dir(id), syncUndoFile))
	if err != nil || json.Unmarshal(data, &u) != nil || len(u.Legs) == 0 {
		return nil, errors.New("there's no sync to undo")
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	var out []LegResult
	var failed []rebased
	for _, r := range u.Legs {
		res, retry := a.undoLeg(ctx, c, r)
		if retry {
			failed = append(failed, r)
		}
		out = append(out, res)
	}
	if u.Legs = failed; len(failed) > 0 {
		a.writeSyncUndo(id, u)
	} else {
		a.dropSyncUndo(id)
	}
	go a.refresh(id, false)
	return out, nil
}

// undoLeg resets one leg; retry reports a refused reset, which the user can
// clear and undo again.
func (a *App) undoLeg(ctx context.Context, c *change.Change, r rebased) (res LegResult, retry bool) {
	l, err := c.Leg(r.Leg)
	if err != nil {
		return LegResult{Leg: r.Leg, Message: err.Error()}, false
	}
	dir := l.Dir()
	if cur := gitx.CurrentBranch(ctx, dir); cur != c.BranchOf(l) {
		return LegResult{Leg: r.Leg, Message: fmt.Sprintf("left alone: on %s now, not %s", cur, c.BranchOf(l))}, false
	}
	if head, _ := gitx.Run(ctx, dir, "rev-parse", "HEAD"); head != r.After {
		return LegResult{Leg: r.Leg, Message: "left alone: it has new commits since the sync"}, false
	}
	if pushed, _ := gitx.Run(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+c.BranchOf(l)); pushed == r.After {
		return LegResult{Leg: r.Leg, Message: "left alone: the synced commits are already pushed"}, false
	}
	if _, err := gitx.Run(ctx, dir, "reset", "--keep", r.Before); err != nil {
		return LegResult{Leg: r.Leg, Message: core.FirstLine(err.Error())}, true
	}
	return LegResult{Leg: r.Leg, OK: true, Message: "back on " + core.ShortSHA(r.Before) + ", as before the sync"}, false
}
