package main

import (
	"context"
	"time"

	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

// Unpushed is a leg whose local work a tester's checkout wouldn't get.
type Unpushed struct {
	Leg string `json:"leg"`
	// NoBranch is set when origin has no copy of the change's branch.
	NoBranch bool `json:"noBranch"`
	Commits  int  `json:"commits"`
	Dirty    int  `json:"dirty"`
}

// ShareCheck lists the legs with commits, a branch or files not on origin.
func (a *App) ShareCheck(id string) ([]Unpushed, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	var out []Unpushed
	for i := range c.Legs {
		l := &c.Legs[i]
		dir, local, remote := l.Dir(), "refs/heads/"+c.BranchOf(l), "refs/remotes/origin/"+c.BranchOf(l)
		if !gitx.HasRemote(ctx, dir, "origin") || !gitx.RefExists(ctx, dir, local) {
			continue
		}
		u := Unpushed{Leg: l.Name(), NoBranch: !gitx.RefExists(ctx, dir, remote)}
		if !u.NoBranch {
			u.Commits = gitx.CountAhead(ctx, dir, remote, local)
		}
		if gitx.CurrentBranch(ctx, dir) == c.BranchOf(l) {
			u.Dirty, _ = gitx.Dirty(ctx, dir)
		}
		if u.NoBranch || u.Commits > 0 || u.Dirty > 0 {
			out = append(out, u)
		}
	}
	return out, nil
}

// PushLeg pushes the change's branch in one repo, without forcing.
func (a *App) PushLeg(id, leg string) error {
	unlock, err := a.claim(id, "a push")
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	l, err := c.Leg(leg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	if err := core.PushBranch(ctx, c, l, false); err != nil {
		return err
	}
	a.activity(id, l.Name()+": pushed "+c.BranchOf(l), "muted")
	go a.refresh(id, false)
	return nil
}
