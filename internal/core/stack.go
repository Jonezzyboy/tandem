package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// Stack is the straight line of parts c belongs to, bottom first: c's
// parents, c, then the parts stacked on it. A part whose parent is gone, as
// once that parent is cleaned, starts the line.
func Stack(all []*change.Change, c *change.Change) []*change.Change {
	byID := map[string]*change.Change{}
	for _, x := range all {
		byID[x.ID] = x
	}
	byID[c.ID] = c
	line := []*change.Change{c}
	for p := byID[c.Parent]; p != nil && !slices.Contains(line, p); p = byID[p.Parent] {
		line = slices.Insert(line, 0, p)
	}
	for top := c; ; {
		next := child(all, top)
		if next == nil || slices.Contains(line, next) {
			return line
		}
		line = append(line, next)
		top = next
	}
}

// child is the part stacked directly on c; the oldest wins should a second
// have been made by hand.
func child(all []*change.Change, c *change.Change) *change.Change {
	var found *change.Change
	for _, x := range all {
		if x.Parent == c.ID && x.ID != c.ID && (found == nil || x.Created.Before(found.Created)) {
			found = x
		}
	}
	return found
}

// NextPartName is the branch a part stacked on parent gets by default: the
// bottom part's branch numbered by its place in the stack, as DEV-1-2 for the
// second. It refuses a parent that already has a part on top, since stacks are
// a straight line.
func NextPartName(store change.Store, parent *change.Change) (string, error) {
	// List still returns the readable changes when another one is corrupt.
	all, err := store.List()
	if len(all) == 0 && err != nil {
		return "", err
	}
	if top := child(all, parent); top != nil {
		return "", fmt.Errorf("%s already has %s stacked on it: stack the new part on the top one", parent.ID, top.ID)
	}
	line := Stack(all, parent)
	for n := len(line) + 1; ; n++ {
		name := line[0].Branch + "-" + strconv.Itoa(n)
		if !store.Exists(name) {
			return name, nil
		}
	}
}

// StackEntry is one part of a stack as views show it.
type StackEntry struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Branch string `json:"branch"`
}

// StackEntries lists c's stack for a view; a change on its own has none.
func StackEntries(all []*change.Change, c *change.Change) []StackEntry {
	line := Stack(all, c)
	if len(line) < 2 {
		return []StackEntry{}
	}
	out := make([]StackEntry, len(line))
	for i, x := range line {
		out[i] = StackEntry{ID: x.ID, Title: x.Title, Branch: x.Branch}
	}
	return out
}

// Ancestors is c's parent, its parent, and so on up the stack, nearest first.
func Ancestors(store change.Store, c *change.Change) []*change.Change {
	var out []*change.Change
	seen := map[string]bool{c.ID: true}
	for id := c.Parent; id != "" && !seen[id]; {
		p, err := store.Load(id)
		if err != nil {
			break
		}
		seen[id] = true
		out = append(out, p)
		id = p.Parent
	}
	return out
}

// legBase is the branch a new leg for r is cut from and PR'd into. A part's
// leg sits on the branch of its nearest ancestor with a leg in r. Otherwise an
// existing branch whose open PR targets another branch than the default is
// taken as stacked on that branch, reported as stackedOn.
func legBase(ctx context.Context, r workspace.Repo, branch string, ancestors []*change.Change) (base gitx.Base, stackedOn string, err error) {
	for _, a := range ancestors {
		if l, err := a.Leg(r.Name); err == nil && l.Repo == r.Name {
			return branchBase(ctx, r.Path, a.BranchOf(l), true), "", nil
		}
	}
	def, err := gitx.DefaultBase(ctx, r.Path)
	if err != nil || len(ancestors) > 0 {
		return def, "", err
	}
	if !gitx.RefExists(ctx, r.Path, "refs/heads/"+branch) && !gitx.RefExists(ctx, r.Path, "refs/remotes/origin/"+branch) {
		return def, "", nil
	}
	pr, err := gh.View(ctx, r.Path, branch)
	if err != nil || pr == nil || pr.State != "OPEN" || pr.BaseRefName == "" || pr.BaseRefName == def.Branch {
		return def, "", nil
	}
	return branchBase(ctx, r.Path, pr.BaseRefName, false), pr.BaseRefName, nil
}

// branchBase compares against origin's copy of branch, or the local one with
// preferLocal (a parent part's newest work is the user's own) or when origin
// lacks it.
func branchBase(ctx context.Context, dir, branch string, preferLocal bool) gitx.Base {
	local := gitx.RefExists(ctx, dir, "refs/heads/"+branch)
	if (preferLocal && local) || !gitx.RefExists(ctx, dir, "refs/remotes/origin/"+branch) {
		return gitx.Base{Branch: branch, Ref: branch}
	}
	return gitx.Base{Branch: branch, Ref: "origin/" + branch}
}

// linkStack connects c to the rest of its stack after Start: a part found to
// sit on another change's branch gets that change as parent, and changes found
// sitting on a new c's branch get c. A base no change tracks is reported on
// its result.
func linkStack(store change.Store, c *change.Change, created bool, results []AddResult) error {
	// List still returns the readable changes when another one is corrupt.
	all, _ := store.List()
	byBranch := map[string]*change.Change{}
	for _, x := range all {
		if x.ID != c.ID {
			for i := range x.Legs {
				byBranch[x.BranchOf(&x.Legs[i])] = x
			}
		}
	}
	for i := range results {
		on := results[i].StackedOn
		if on == "" {
			continue
		}
		switch p := byBranch[on]; {
		case p == nil:
			results[i].Warning = join(results[i].Warning, "stacked on "+on+", which no change tracks: start a change for "+on+" to manage the stack")
		case c.Parent == "":
			c.Parent = p.ID
		case c.Parent != p.ID:
			results[i].Warning = join(results[i].Warning, "stacked on "+on+", but "+c.ID+" is already stacked on "+c.Parent)
		}
	}
	if !created || child(all, c) != nil {
		return nil
	}
	var kids []*change.Change
	for _, x := range all {
		if x.Parent == "" && x.ID != c.ID && slices.ContainsFunc(x.Legs, func(l change.Leg) bool { return c.HasBranch(l.Base) }) {
			kids = append(kids, x)
		}
	}
	if len(kids) == 0 {
		return nil
	}
	slices.SortFunc(kids, func(a, b *change.Change) int { return a.Created.Compare(b.Created) })
	return store.Update(kids[0].ID, func(n *change.Change) { n.Parent = c.ID })
}

// MoveResult is what MoveUp did to one leg.
type MoveResult struct {
	Leg *change.Leg
	// From and To are the base the leg left and the one it moved onto.
	From, To string
	Moved    bool
	// Pushed says the rebased branch reached origin and its PR now targets To.
	Pushed  bool
	Message string
	Err     error
}

// MoveUp moves each leg of c that sits on an ancestor's leg whose PR has merged
// onto that leg's own base: its commits are replayed onto the new base, and
// when its branch was in step with origin, the branch is pushed with a lease
// and its PR retargeted. A leg with commits not yet pushed is moved only when
// explicit (a sync the user asked for), and then left for the next publish.
// A leg off its branch with uncommitted work, or whose replay conflicts, is
// left as it was. c's legs get their new bases; the caller saves c.
func MoveUp(ctx context.Context, c *change.Change, ancestors []*change.Change, explicit bool) []MoveResult {
	var out []MoveResult
	for i := range c.Legs {
		l := &c.Legs[i]
		if pl, tip := mergedParent(ctx, l, ancestors); pl != nil {
			out = append(out, moveLeg(ctx, c, l, tip, pl.Base, pl.BaseRef, explicit))
		}
	}
	return out
}

// CanMoveUp reports whether MoveUp has a leg to move, touching nothing.
func CanMoveUp(ctx context.Context, c *change.Change, ancestors []*change.Change) bool {
	return slices.ContainsFunc(c.Legs, func(l change.Leg) bool {
		pl, _ := mergedParent(ctx, &l, ancestors)
		return pl != nil
	})
}

// mergedParent finds the ancestor leg l sits on, when that leg's PR has
// merged, with the merged branch tip.
func mergedParent(ctx context.Context, l *change.Leg, ancestors []*change.Change) (*change.Leg, string) {
	at := slices.IndexFunc(ancestors, func(a *change.Change) bool { return a.HasBranch(l.Base) })
	if at < 0 {
		return nil, ""
	}
	parent := ancestors[at]
	pl, err := parent.Leg(l.Repo)
	if err != nil || pl.Repo != l.Repo {
		return nil, ""
	}
	pr, err := ViewPR(ctx, parent, pl)
	if err != nil || pr == nil || pr.State != "MERGED" || pr.HeadRefOid == "" {
		return nil, ""
	}
	return pl, pr.HeadRefOid
}

// conflicted holds the moves (repo, branch tip, old base tip, new base tip)
// whose rebase conflicted, so a background retry waits for one to change.
var conflicted sync.Map

func moveLeg(ctx context.Context, c *change.Change, l *change.Leg, oldTip, base, baseRef string, explicit bool) MoveResult {
	res := MoveResult{Leg: l, From: l.Base, To: base}
	fail := func(msg string) MoveResult {
		res.Message = msg
		return res
	}
	dir := l.Dir()
	if gitx.HasRemote(ctx, dir, "origin") {
		if err := gitx.Fetch(ctx, dir); err != nil {
			res.Err = err
			return res
		}
	}
	ref := "refs/heads/" + c.BranchOf(l)
	before, err := gitx.Run(ctx, dir, "rev-parse", "--verify", "--quiet", ref)
	if err != nil {
		return fail("no local " + c.BranchOf(l) + " to move")
	}
	// Rebased by hand: replaying from the merged parent would re-apply its squashed commit.
	// A branch still holding the parent's last commit only sits on a base that hasn't taken the merge yet.
	if _, err := gitx.Run(ctx, dir, "merge-base", "--is-ancestor", baseRef, ref); err == nil && !holdsCommit(ctx, dir, oldTip, ref) {
		l.Base, l.BaseRef, res.Moved = base, baseRef, true
		res.Message = "already on " + base
		if l.PR != 0 {
			if err := gh.EditBase(ctx, dir, l.PR, base); err != nil {
				res.Err = fmt.Errorf("already on %s, but retargeting #%d failed: %s", base, l.PR, FirstLine(err.Error()))
			}
		}
		return res
	}
	remote, _ := gitx.Run(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+c.BranchOf(l))
	inStep := remote == "" || remote == before
	if !inStep && !explicit {
		return fail(c.BranchOf(l) + " has commits not pushed: push them, or sync, to move it onto " + base)
	}
	conflictMsg := "conflict moving onto " + base + ": left on " + res.From + ", rebase by hand"
	baseSHA, _ := gitx.Run(ctx, dir, "rev-parse", "--verify", "--quiet", baseRef)
	attempt := strings.Join([]string{dir, before, oldTip, baseSHA}, "\x00")
	if _, failed := conflicted.Load(attempt); failed && !explicit {
		return fail(conflictMsg)
	}
	if !haveCommit(ctx, dir, oldTip) {
		return fail("can't fetch " + ShortSHA(oldTip) + ", the last commit of the merged " + res.From + ": left on it, rebase by hand")
	}
	work, done, err := rebaseDir(ctx, l, c.BranchOf(l))
	if err != nil {
		return fail(FirstLine(err.Error()))
	}
	defer done()
	if err := gitx.Rebase(ctx, work, "--onto", baseRef, oldTip); err != nil {
		if errors.Is(err, gitx.ErrRebasing) {
			return fail(err.Error())
		}
		if ctx.Err() != nil {
			return fail("stopped moving onto " + base)
		}
		// Only a conflict waits for the branch or base to change; a held lock or in-the-way file is retried.
		if !strings.Contains(strings.ToLower(err.Error()), "could not apply") {
			return fail("moving onto " + base + ": " + FirstLine(err.Error()))
		}
		conflicted.Store(attempt, true)
		return fail(conflictMsg)
	}
	l.Base, l.BaseRef, res.Moved = base, baseRef, true
	res.Message = "moved onto " + base
	if !inStep || remote == "" {
		if remote != "" {
			res.Message += " · publish with force-with-lease to update the PR"
		}
		return res
	}
	if _, err := gitx.Run(ctx, dir, "push", "--quiet", "--force-with-lease="+c.BranchOf(l)+":"+before, "origin", c.BranchOf(l)); err != nil {
		res.Err = fmt.Errorf("moved onto %s but the push failed: %s", base, FirstLine(err.Error()))
		return res
	}
	if l.PR != 0 {
		if err := gh.EditBase(ctx, dir, l.PR, base); err != nil {
			res.Err = fmt.Errorf("moved onto %s and pushed, but retargeting #%d failed: %s", base, l.PR, FirstLine(err.Error()))
			return res
		}
	}
	res.Pushed = true
	res.Message += " and pushed"
	return res
}

// rebaseDir is where branch can be rebased without disturbing the user: the
// leg's own checkout (clone or worktree) when it has branch checked out and no
// uncommitted work, else a temporary worktree, which done removes.
func rebaseDir(ctx context.Context, l *change.Leg, branch string) (string, func(), error) {
	dir := l.Dir()
	if gitx.CurrentBranch(ctx, dir) == branch {
		n, err := gitx.Dirty(ctx, dir)
		if err != nil {
			return "", nil, err
		}
		if n > 0 {
			return "", nil, fmt.Errorf("uncommitted files on %s: commit or stash them to move it", branch)
		}
		return dir, func() {}, nil
	}
	tmp, err := os.MkdirTemp("", "tandem-move-")
	if err != nil {
		return "", nil, err
	}
	work := filepath.Join(tmp, l.Name())
	if _, err := gitx.Run(ctx, dir, "worktree", "add", "--quiet", work, branch); err != nil {
		os.RemoveAll(tmp)
		return "", nil, err
	}
	return work, func() {
		gitx.Run(context.WithoutCancel(ctx), dir, "worktree", "remove", "--force", work)
		os.RemoveAll(tmp)
	}, nil
}
