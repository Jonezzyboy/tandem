package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

type AddResult struct {
	Repo workspace.Repo
	// Existing is set when the repo was already a leg; nothing was done.
	Existing bool
	Leg      change.Leg
	// Created is false when the branch already existed; Switched is whether
	// the repo now has it checked out.
	Created  bool
	Switched bool
	// StackedOn is the branch an existing branch's open PR targets, when that
	// isn't the repo's default: the leg sits on it.
	StackedOn string
	Warning   string
	Err       error
}

type StartOptions struct {
	// Worktrees applies when the change is created: each leg becomes a worktree
	// under the change's directory, leaving the clones' checkouts alone.
	Worktrees bool
	// Ticket, when set, replaces the change's Jira link.
	Ticket string
	// DefaultTicket is the Jira link a new change gets when Ticket is empty.
	DefaultTicket string
	// Parent stacks a new change on that change: each leg is cut from the
	// branch of the nearest part below with that repo, and the ticket and
	// title carry over unless given.
	Parent string
	// Branches gives a repo, by full name, its own branch instead of the
	// change's, such as an existing branch named differently there.
	Branches map[string]string
}

// Start loads or creates change id and, per repo concurrently, creates the
// change's branch. By default it is checked out in the repo's clone, and a
// repo with uncommitted work keeps its current branch, with a warning; a
// worktree change instead gets a worktree per repo. It saves the change when
// any leg exists. Repos sharing a bare name are rejected before anything changes.
func Start(ctx context.Context, store change.Store, id, title string, repos []workspace.Repo, o StartOptions) (*change.Change, []AddResult, error) {
	if err := change.ValidateID(id); err != nil {
		return nil, nil, err
	}
	c, err := store.Load(id)
	created := errors.Is(err, fs.ErrNotExist)
	switch {
	case created:
		// The id is the branch name, and git refuses some ids ValidateID allows, such as "HEAD" or "x.".
		if err := validBranch(ctx, id); err != nil {
			return nil, nil, err
		}
		if err := store.CheckNew(id); err != nil {
			return nil, nil, err
		}
		if err := store.CheckWritable(); err != nil {
			return nil, nil, err
		}
		c = &change.Change{ID: id, Branch: id, Created: time.Now().UTC(), Worktrees: o.Worktrees, Ticket: o.DefaultTicket}
		if o.Parent != "" {
			p, err := store.Load(o.Parent)
			if err != nil {
				return nil, nil, err
			}
			if _, err := NextPartName(store, p); err != nil {
				return nil, nil, err
			}
			c.Parent, c.Worktrees = p.ID, p.UsesWorktrees()
			if c.Ticket == "" {
				c.Ticket = p.Ticket
			}
			if title == "" {
				title = p.Title
			}
		}
	case err != nil:
		return nil, nil, err
	case o.Parent != "" && c.Parent != o.Parent:
		return nil, nil, fmt.Errorf("%s already exists and isn't a part of %s: pick another name", id, o.Parent)
	}
	ancestors := Ancestors(store, c)
	if title != "" {
		c.Title = title
	}
	if o.Ticket != "" {
		c.Ticket = o.Ticket
	}

	names := map[string]string{}
	for _, l := range c.Legs {
		names[l.Name()] = l.Repo
	}
	results := make([]AddResult, len(repos))
	for i, r := range repos {
		results[i].Repo = r
		short := filepath.Base(r.Name)
		if prev, ok := names[short]; ok {
			if prev == r.Name {
				results[i].Existing = true
				continue
			}
			return nil, nil, fmt.Errorf("%s and %s share the name %s; one change can hold only one of them", prev, r.Name, short)
		}
		names[short] = r.Name
		if b := o.Branches[r.Name]; b != "" {
			if err := validBranch(ctx, b); err != nil {
				return nil, nil, err
			}
		}
	}

	worktrees := c.UsesWorktrees()
	var wg sync.WaitGroup
	for i := range results {
		if results[i].Existing {
			continue
		}
		branch := c.Branch
		if b := o.Branches[results[i].Repo.Name]; b != "" {
			branch = b
		}
		wg.Go(func() {
			if worktrees {
				addWorktreeLeg(ctx, store.Dir(c.ID), branch, ancestors, &results[i])
			} else {
				addLeg(ctx, branch, ancestors, &results[i])
			}
			if branch != c.Branch {
				results[i].Leg.Branch = branch
			}
		})
	}
	wg.Wait()
	var added []change.Leg
	for _, r := range results {
		if !r.Existing && r.Err == nil {
			added = append(added, r.Leg)
		}
	}
	c.Legs = append(c.Legs, added...)
	if len(c.Legs) == 0 {
		return c, results, nil
	}
	if err := linkStack(store, c, created, results); err != nil {
		return c, results, err
	}
	if created {
		return c, results, store.Create(c)
	}
	// The fetches above take seconds: write only what Start set over the
	// change as saved now, so the app's edits meanwhile survive.
	parent := c.Parent
	err = store.Update(id, func(n *change.Change) {
		for _, l := range added {
			if _, err := n.Leg(l.Repo); err != nil {
				n.Legs = append(n.Legs, l)
			}
		}
		if title != "" {
			n.Title = title
		}
		if o.Ticket != "" {
			n.Ticket = o.Ticket
		}
		if n.Parent == "" {
			n.Parent = parent
		}
		c = n
	})
	return c, results, err
}

func prepareLeg(ctx context.Context, branch string, ancestors []*change.Change, res *AddResult) (gitx.Base, bool) {
	r := res.Repo
	if gitx.HasRemote(ctx, r.Path, "origin") {
		if err := gitx.Fetch(ctx, r.Path); err != nil {
			res.Warning = "fetch failed, used local refs"
		}
	}
	base, stackedOn, err := legBase(ctx, r, branch, ancestors)
	res.StackedOn = stackedOn
	res.Err = err
	return base, err == nil
}

func addLeg(ctx context.Context, branch string, ancestors []*change.Change, res *AddResult) {
	base, ok := prepareLeg(ctx, branch, ancestors, res)
	if !ok {
		return
	}
	r := res.Repo
	if res.Created, res.Err = workspace.CreateBranch(ctx, r.Path, branch, base); res.Err != nil {
		return
	}
	res.Leg = change.Leg{Repo: r.Name, Source: r.Path, Base: base.Branch, BaseRef: base.Ref}
	if err := gitx.Switch(ctx, r.Path, branch); err != nil {
		res.Warning = join(res.Warning, "stayed on "+orDetached(gitx.CurrentBranch(ctx, r.Path))+": "+FirstLine(err.Error()))
		return
	}
	res.Switched = true
}

func addWorktreeLeg(ctx context.Context, dir, branch string, ancestors []*change.Change, res *AddResult) {
	base, ok := prepareLeg(ctx, branch, ancestors, res)
	if !ok {
		return
	}
	r := res.Repo
	dst := filepath.Join(dir, filepath.Base(r.Name))
	if res.Created, res.Err = workspace.AddWorktree(ctx, r.Path, dst, branch, base); res.Err != nil {
		return
	}
	res.Leg = change.Leg{Repo: r.Name, Source: r.Path, Worktree: dst, Base: base.Branch, BaseRef: base.Ref}
	res.Switched = true
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

func orDetached(branch string) string {
	if branch == "" {
		return "a detached HEAD"
	}
	return branch
}

type SwitchResult struct {
	Leg *change.Leg
	// To is the branch the repo was asked onto; Err says why it stayed put.
	To  string
	Err error
	// Skipped is set for worktree legs, which always have the change's branch.
	Skipped bool
}

// Switch checks out the change's branch in every leg, or with toBase each
// leg's base branch. Legs with uncommitted work are left as they are, and
// worktree legs are skipped.
func Switch(ctx context.Context, c *change.Change, toBase bool) []SwitchResult {
	out := make([]SwitchResult, len(c.Legs))
	var wg sync.WaitGroup
	for i := range c.Legs {
		l := &c.Legs[i]
		to := c.BranchOf(l)
		if toBase {
			to = l.Base
		}
		out[i] = SwitchResult{Leg: l, To: to}
		if l.Worktree != "" {
			out[i].To, out[i].Skipped = c.BranchOf(l), true
			continue
		}
		wg.Go(func() { out[i].Err = gitx.Switch(ctx, l.Dir(), to) })
	}
	wg.Wait()
	return out
}
