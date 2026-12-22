package core

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/jira"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// BranchRepo is a repo that already has a change's branch.
type BranchRepo struct {
	Repo workspace.Repo
	// Local and Remote say where the branch is: refs/heads or refs/remotes/origin.
	Local, Remote bool
	// Ahead counts the branch's commits not on the repo's base.
	Ahead int
	// Current is set when the clone has the branch checked out.
	Current bool
}

// scanLimit bounds the git processes FindBranch runs at once.
const scanLimit = 16

// FindBranch reports which repos have branch locally or on origin, by name.
// It reads refs as they are, without fetching, so it stays quick across every
// clone under the roots.
func FindBranch(ctx context.Context, repos []workspace.Repo, branch string) []BranchRepo {
	found := make([]*BranchRepo, len(repos))
	sem := make(chan struct{}, scanLimit)
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			found[i] = findBranch(ctx, r, branch)
		})
	}
	wg.Wait()
	var out []BranchRepo
	for _, b := range found {
		if b != nil {
			out = append(out, *b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Repo.Name < out[j].Repo.Name })
	return out
}

// KeyBranches lists the branch names, local or on origin, in any of repos
// that carry Jira key, as DEV-1-login does DEV-1; key itself is left out.
func KeyBranches(ctx context.Context, repos []workspace.Repo, key string) []string {
	found := make([][]string, len(repos))
	sem := make(chan struct{}, scanLimit)
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			if !gitx.MayHaveBranchWith(r.Path, key) {
				return
			}
			out, err := gitx.Run(ctx, r.Path, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes/origin")
			if err != nil {
				return
			}
			for ref := range strings.SplitSeq(out, "\n") {
				name := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/origin/")
				if k, _ := jira.KeyInBranch(name); k == key && name != key {
					found[i] = append(found[i], name)
				}
			}
		})
	}
	wg.Wait()
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(found...))))
}

func findBranch(ctx context.Context, r workspace.Repo, branch string) *BranchRepo {
	if !gitx.MayHaveRef(r.Path, "refs/heads/"+branch) && !gitx.MayHaveRef(r.Path, "refs/remotes/origin/"+branch) {
		return nil
	}
	b := BranchRepo{
		Repo:   r,
		Local:  gitx.RefExists(ctx, r.Path, "refs/heads/"+branch),
		Remote: gitx.RefExists(ctx, r.Path, "refs/remotes/origin/"+branch),
	}
	if !b.Local && !b.Remote {
		return nil
	}
	ref := "refs/heads/" + branch
	if !b.Local {
		ref = "refs/remotes/origin/" + branch
	}
	if base, err := gitx.DefaultBase(ctx, r.Path); err == nil {
		b.Ahead = gitx.CountAhead(ctx, r.Path, base.Ref, ref)
	}
	b.Current = gitx.CurrentBranch(ctx, r.Path) == branch
	return &b
}

// SetBranch points change c at branch, moving every leg that follows the
// change's branch; legs on their own branch keep it. c is updated, not saved.
func SetBranch(ctx context.Context, c *change.Change, branch string) error {
	if branch == c.Branch {
		return nil
	}
	if err := validBranch(ctx, branch); err != nil {
		return err
	}
	var legs []*change.Leg
	for i := range c.Legs {
		if c.Legs[i].Branch == "" {
			legs = append(legs, &c.Legs[i])
		}
	}
	if err := repoint(ctx, c, legs, branch); err != nil {
		return err
	}
	c.Branch = branch
	for i := range c.Legs {
		if c.Legs[i].Branch == branch {
			c.Legs[i].Branch = ""
		}
	}
	dropPRs(ctx, legs)
	return nil
}

// SetLegBranch points leg l of c alone at branch, which becomes its own
// unless it is the change's. c is updated, not saved.
func SetLegBranch(ctx context.Context, c *change.Change, l *change.Leg, branch string) error {
	if branch == c.BranchOf(l) {
		return nil
	}
	if err := validBranch(ctx, branch); err != nil {
		return err
	}
	if err := repoint(ctx, c, []*change.Leg{l}, branch); err != nil {
		return err
	}
	l.Branch = branch
	if branch == c.Branch {
		l.Branch = ""
	}
	dropPRs(ctx, []*change.Leg{l})
	return nil
}

// repoint moves legs from their branch to branch. A leg that already has
// branch, locally or on origin, uses it as it is; any other leg's branch is
// renamed to it. Worktree legs are moved onto it. Every leg is checked first,
// and steps already taken are undone if one fails.
func repoint(ctx context.Context, c *change.Change, legs []*change.Leg, branch string) error {
	type step struct {
		l             *change.Leg
		old           string
		local, remote bool
	}
	var steps []step
	for _, l := range legs {
		s := step{l: l, old: c.BranchOf(l),
			local:  gitx.RefExists(ctx, l.Dir(), "refs/heads/"+branch),
			remote: gitx.RefExists(ctx, l.Dir(), "refs/remotes/origin/"+branch)}
		if !s.local && !s.remote && !gitx.RefExists(ctx, l.Dir(), "refs/heads/"+s.old) {
			return fmt.Errorf("%s has neither %s nor %s", l.Name(), branch, s.old)
		}
		if l.Worktree != "" && (s.local || s.remote) {
			if n, err := gitx.Dirty(ctx, l.Dir()); err != nil {
				return err
			} else if n > 0 {
				return fmt.Errorf("%s has uncommitted work: commit or stash it first", l.Name())
			}
		}
		steps = append(steps, s)
	}
	var undo []func()
	rollback := func(err error) error {
		for _, u := range slices.Backward(undo) {
			u()
		}
		return err
	}
	for _, s := range steps {
		dir, old := s.l.Dir(), s.old
		if !s.local && !s.remote {
			if _, err := gitx.Run(ctx, dir, "branch", "-m", old, branch); err != nil {
				return rollback(fmt.Errorf("%s: %w", s.l.Name(), err))
			}
			undo = append(undo, func() { gitx.Run(context.WithoutCancel(ctx), dir, "branch", "-m", branch, old) })
			continue
		}
		if !s.local {
			if _, err := gitx.Run(ctx, dir, "branch", "--quiet", "--track", branch, "origin/"+branch); err != nil {
				return rollback(fmt.Errorf("%s: %w", s.l.Name(), err))
			}
			undo = append(undo, func() { gitx.Run(context.WithoutCancel(ctx), dir, "branch", "-D", branch) })
		}
		if s.l.Worktree != "" {
			if err := gitx.Switch(ctx, dir, branch); err != nil {
				return rollback(fmt.Errorf("%s: %w", s.l.Name(), err))
			}
			undo = append(undo, func() { gitx.Switch(context.WithoutCancel(ctx), dir, old) })
		}
	}
	return nil
}

// dropPRs forgets each moved leg's PR unless it merged: a merged one stays so
// the leg isn't published again, and the new branch's PR is found by name.
func dropPRs(ctx context.Context, legs []*change.Leg) {
	for _, l := range legs {
		if l.PR == 0 {
			continue
		}
		if pr, err := gh.View(ctx, l.Dir(), strconv.Itoa(l.PR)); err == nil && pr != nil && pr.State == "MERGED" {
			continue
		}
		l.PR, l.PRURL = 0, ""
	}
}

func validBranch(ctx context.Context, branch string) error {
	if _, err := gitx.Run(ctx, "", "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	if strings.Trim(branch, "0123456789") == "" {
		return fmt.Errorf("invalid branch name %q: gh reads an all-digit branch as a PR number", branch)
	}
	return nil
}
