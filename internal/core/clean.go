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
	"syscall"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

type WorktreeRef struct {
	Path   string
	Source string
}

type BranchRef struct {
	Repo   string
	Source string
	Branch string
	// SHA is the branch's tip when it was judged safe to delete; Clean leaves
	// it alone if it has moved since.
	SHA string
}

// SwitchRef is a repo that has the change's Branch checked out and must move
// to Base before the branch can be deleted.
type SwitchRef struct {
	Repo   string
	Source string
	Branch string
	Base   string
}

// CleanCandidate is one change and exactly what cleaning it would do.
// Only Ready candidates may be cleaned; Reason says why one is not.
type CleanCandidate struct {
	Change   *change.Change
	Ready    bool
	Reason   string
	Switches []SwitchRef
	Branches []BranchRef
	// Kept are local branches left alone, e.g. for a PR closed unmerged.
	Kept []BranchRef
	// Worktrees belong to legs made before changes used branches.
	Worktrees []WorktreeRef
	Files     []string
	Dir       string
	// Warnings is work a discard throws away or leaves behind.
	Warnings []string
}

// CleanCandidates checks every change, or only ids when given. A change is
// ready when each leg's PR merged or closed (or it never had commits), and no
// repo holds uncommitted or unpushed work for it.
func CleanCandidates(ctx context.Context, store change.Store, ids ...string) ([]CleanCandidate, error) {
	// List still returns the readable changes when another one is corrupt.
	all, err := store.List()
	if len(all) == 0 && err != nil {
		return nil, err
	}
	todo := all
	if len(ids) > 0 {
		// A part is checked with its whole stack, as the parts above it decide whether it can go.
		stacked := map[string]bool{}
		for _, c := range all {
			if slices.Contains(ids, c.ID) {
				for _, x := range Stack(all, c) {
					stacked[x.ID] = true
				}
			}
		}
		todo = slices.DeleteFunc(slices.Clone(all), func(c *change.Change) bool { return !stacked[c.ID] })
	}
	out := make([]CleanCandidate, len(todo))
	sem := make(chan struct{}, scanLimit)
	var wg sync.WaitGroup
	for i, c := range todo {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = candidate(ctx, store, c)
		})
	}
	wg.Wait()
	byID := map[string]*CleanCandidate{}
	for i := range out {
		byID[out[i].Change.ID] = &out[i]
	}
	// A part stacked on another holds it only while the part itself can't be cleaned too.
	ownReady := map[string]bool{}
	for _, cc := range out {
		ownReady[cc.Change.ID] = cc.Ready
	}
	var cleanable func(id string, seen map[string]bool) bool
	cleanable = func(id string, seen map[string]bool) bool {
		cc := byID[id]
		if cc == nil || !ownReady[id] || seen[id] {
			return false
		}
		seen[id] = true
		for _, kid := range stackedOn(all, cc.Change) {
			if !cleanable(kid, seen) {
				return false
			}
		}
		return true
	}
	for i, c := range todo {
		var holding []string
		for _, kid := range stackedOn(all, c) {
			if !cleanable(kid, map[string]bool{}) {
				holding = append(holding, kid)
			}
		}
		if len(holding) == 0 {
			continue
		}
		why := strings.Join(holding, ", ") + " still stacked on it"
		if out[i].Ready {
			out[i].Ready, out[i].Reason = false, why
		} else {
			out[i].Reason += "; " + why
		}
	}
	// A part going back to the branch of a part cleaned with it goes on to that part's base, as that branch is deleted.
	for i := range out {
		if !out[i].Ready {
			continue
		}
		for j, sw := range out[i].Switches {
			out[i].Switches[j].Base = baseBeyond(out, sw.Repo, sw.Base)
		}
	}
	if len(ids) > 0 {
		// Parts pulled in with a stack come along only when they can go too.
		out = slices.DeleteFunc(out, func(cc CleanCandidate) bool { return !cc.Ready && !slices.Contains(ids, cc.Change.ID) })
	}
	return out, nil
}

// baseBeyond follows base past every ready candidate whose branch it is in
// repo, to the branch that stays.
func baseBeyond(cands []CleanCandidate, repo, base string) string {
	for range cands {
		i := slices.IndexFunc(cands, func(cc CleanCandidate) bool {
			return cc.Ready && slices.ContainsFunc(cc.Change.Legs, func(l change.Leg) bool { return l.Repo == repo && cc.Change.BranchOf(&l) == base })
		})
		if i < 0 {
			return base
		}
		l, _ := cands[i].Change.Leg(repo)
		base = l.Base
	}
	return base
}

// stackedOn lists the parts with a leg still cut from c's branch.
func stackedOn(all []*change.Change, c *change.Change) []string {
	var out []string
	for _, x := range all {
		if x.Parent == c.ID && slices.ContainsFunc(x.Legs, func(l change.Leg) bool { return c.HasBranch(l.Base) }) {
			out = append(out, x.ID)
		}
	}
	return out
}

// DiscardCandidate is the change id cleaned whether or not its work landed:
// every leg's local branch goes, and Warnings lists what that costs.
func DiscardCandidate(ctx context.Context, store change.Store, id string) (CleanCandidate, error) {
	c, err := store.Load(id)
	if err != nil {
		return CleanCandidate{}, err
	}
	forgetMissingWorktrees(ctx, c)
	cc := CleanCandidate{Change: c, Dir: store.Dir(c.ID), Ready: true}
	if all, err := store.List(); err == nil {
		for _, id := range stackedOn(all, c) {
			cc.Warnings = append(cc.Warnings, id+" is stacked on "+c.Branch+": its legs stay cut from it until it merges or you rebase them")
		}
	}
	for _, s := range Snapshot(ctx, c, true) {
		l := s.Leg
		if s.StatusErr != nil {
			cc.Warnings = append(cc.Warnings, l.Name()+": can't read git status, so its branch is left alone")
			continue
		}
		if s.PRErr != nil {
			cc.Warnings = append(cc.Warnings, l.Name()+": couldn't read its PR from GitHub")
		}
		if s.OnBranch() && s.Status.Dirty > 0 {
			cc.Warnings = append(cc.Warnings, fmt.Sprintf("%s: %d uncommitted files: the discard stops, deleting nothing, until they are committed or stashed", l.Name(), s.Status.Dirty))
		}
		switch n := unlanded(ctx, c, l); {
		case n > 0:
			cc.Warnings = append(cc.Warnings, fmt.Sprintf("%s: %d commits not pushed are lost", l.Name(), n))
		case s.PR != nil && s.PR.HeadRefOid != "":
			// unlanded is 0 once origin prunes a merged PR's branch.
			if !haveCommit(ctx, l.Dir(), s.PR.HeadRefOid) {
				cc.Warnings = append(cc.Warnings, fmt.Sprintf("%s: can't tell which commits PR #%d has, so unpushed ones may be lost", l.Name(), s.PR.Number))
			} else if n := gitx.CountAhead(ctx, l.Dir(), s.PR.HeadRefOid, "refs/heads/"+c.BranchOf(l)); n > 0 && !gitx.Holds(ctx, l.Dir(), s.PR.HeadRefOid, "refs/heads/"+c.BranchOf(l)) {
				cc.Warnings = append(cc.Warnings, fmt.Sprintf("%s: %d commits not in PR #%d are lost", l.Name(), n, s.PR.Number))
			}
		case s.PR == nil && s.Status.Ahead > 0 && gitx.RefExists(ctx, l.Dir(), "refs/heads/"+c.BranchOf(l)) &&
			!gitx.RefExists(ctx, l.Dir(), "refs/remotes/origin/"+c.BranchOf(l)):
			cc.Warnings = append(cc.Warnings, fmt.Sprintf("%s: %d commits never pushed are lost", l.Name(), s.Status.Ahead))
		}
		if s.PR != nil && s.PR.State == "OPEN" {
			cc.Warnings = append(cc.Warnings, l.Name()+": PR #"+strconv.Itoa(s.PR.Number)+" stays open on GitHub")
		}
		if l.Worktree != "" {
			cc.Worktrees = append(cc.Worktrees, WorktreeRef{Path: l.Worktree, Source: l.Source})
		} else if s.OnBranch() {
			cc.Switches = append(cc.Switches, SwitchRef{Repo: l.Repo, Source: l.Source, Branch: c.BranchOf(l), Base: l.Base})
		}
		cc.Branches = append(cc.Branches, branchRef(ctx, l, c.BranchOf(l)))
	}
	listDir(&cc)
	return cc, nil
}

func branchRef(ctx context.Context, l *change.Leg, branch string) BranchRef {
	sha, _ := gitx.Run(ctx, l.Source, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return BranchRef{Repo: l.Repo, Source: l.Source, Branch: branch, SHA: sha}
}

func candidate(ctx context.Context, store change.Store, c *change.Change) CleanCandidate {
	forgetMissingWorktrees(ctx, c)
	cc := CleanCandidate{Change: c, Dir: store.Dir(c.ID), Ready: true}
	var why []string
	for _, s := range Snapshot(ctx, c, true) {
		l := s.Leg
		ref := branchRef(ctx, l, c.BranchOf(l))
		deletable := false
		switch {
		case s.StatusErr != nil:
			why = append(why, l.Name()+": "+FirstLine(s.StatusErr.Error()))
		case s.PRErr != nil:
			why = append(why, l.Name()+": "+FirstLine(s.PRErr.Error()))
		case s.OnBranch() && s.Status.Dirty > 0:
			why = append(why, fmt.Sprintf("%s: %d uncommitted files on %s", l.Name(), s.Status.Dirty, c.BranchOf(l)))
		case unlanded(ctx, c, l) > 0:
			why = append(why, l.Name()+": commits not pushed")
		case s.PR == nil && s.Status.Ahead == 0:
			deletable = true
		case s.PR == nil:
			why = append(why, fmt.Sprintf("%s: %d commits and no PR", l.Name(), s.Status.Ahead))
		case s.PR.State == "MERGED" && !landed(ctx, l, c.BranchOf(l), s.PR.HeadRefOid):
			why = append(why, l.Name()+": commits not in its merged PR")
		case s.PR.State == "MERGED":
			deletable = true
		case s.PR.State == "CLOSED":
			cc.Kept = append(cc.Kept, ref)
		default:
			why = append(why, l.Name()+": PR #"+strconv.Itoa(s.PR.Number)+" still open")
		}
		if l.Worktree != "" {
			cc.Worktrees = append(cc.Worktrees, WorktreeRef{Path: l.Worktree, Source: l.Source})
		} else if deletable && s.OnBranch() {
			cc.Switches = append(cc.Switches, SwitchRef{Repo: l.Repo, Source: l.Source, Branch: c.BranchOf(l), Base: l.Base})
		}
		if deletable {
			cc.Branches = append(cc.Branches, ref)
		}
	}
	if len(why) > 0 {
		cc.Ready, cc.Reason = false, strings.Join(why, "; ")
	}
	listDir(&cc)
	return cc
}

// listDir sets the files clean deletes, and warns of folders it leaves, such
// as a worktree td remove left behind.
func listDir(cc *CleanCandidate) {
	entries, _ := os.ReadDir(cc.Dir)
	var kept []string
	for _, e := range entries {
		p := filepath.Join(cc.Dir, e.Name())
		switch {
		case !e.IsDir():
			cc.Files = append(cc.Files, p)
		case !slices.ContainsFunc(cc.Worktrees, func(w WorktreeRef) bool { return filepath.Clean(w.Path) == p }):
			kept = append(kept, e.Name())
		}
	}
	if len(kept) > 0 {
		cc.Warnings = append(cc.Warnings, fmt.Sprintf("%s stays: it still holds %s", cc.Dir, strings.Join(kept, ", ")))
	}
}

func unpushed(ctx context.Context, c *change.Change, l *change.Leg) int {
	return gitx.CountAhead(ctx, l.Dir(), "refs/remotes/origin/"+c.BranchOf(l), "refs/heads/"+c.BranchOf(l))
}

// unlanded is unpushed, or 0 when origin's branch already holds the work
// rebased: cleanup must not mistake a stale pre-rebase branch for new work.
func unlanded(ctx context.Context, c *change.Change, l *change.Leg) int {
	if gitx.Holds(ctx, l.Dir(), "refs/remotes/origin/"+c.BranchOf(l), "refs/heads/"+c.BranchOf(l)) {
		return 0
	}
	return unpushed(ctx, c, l)
}

// landed reports whether the local branch holds nothing past head, its PR's
// last commit, counting work the PR has rebased or a stacked parent squashed
// in. unpushed can't tell once origin has dropped the merged branch.
func landed(ctx context.Context, l *change.Leg, branch, head string) bool {
	ref := "refs/heads/" + branch
	if !gitx.RefExists(ctx, l.Dir(), ref) {
		return true
	}
	if !haveCommit(ctx, l.Dir(), head) {
		return false
	}
	return gitx.Holds(ctx, l.Dir(), head, ref)
}

// forgetMissingWorktrees points each leg whose worktree was deleted by hand
// back at its clone, and prunes git's record of the worktree so its branch
// can be deleted.
func forgetMissingWorktrees(ctx context.Context, c *change.Change) {
	for i := range c.Legs {
		l := &c.Legs[i]
		if l.Worktree == "" {
			continue
		}
		if _, err := os.Stat(l.Worktree); errors.Is(err, os.ErrNotExist) {
			gitx.Run(ctx, l.Source, "worktree", "prune")
			l.Worktree = ""
		}
	}
}

// haveCommit reports whether dir has sha, fetching it from origin when not:
// a PR's last commit can exist only on GitHub, such as a suggestion applied
// there, and GitHub keeps it after the branch is deleted.
func haveCommit(ctx context.Context, dir, sha string) bool {
	if _, err := gitx.Run(ctx, dir, "cat-file", "-e", sha+"^{commit}"); err == nil {
		return true
	}
	_, err := gitx.Run(ctx, dir, "fetch", "--quiet", "origin", sha)
	return err == nil
}

// Clean does exactly what cc lists: moves repos off the change's branch onto
// their base (git refuses if that would lose work, and the refusal stands),
// removes any legacy worktrees, deletes the listed local branches and the
// change's files, and its directory if that leaves it empty.
func Clean(ctx context.Context, cc CleanCandidate) error {
	if !cc.Ready {
		return fmt.Errorf("%s is not ready to clean: %s", cc.Change.ID, cc.Reason)
	}
	var errs []error
	for _, s := range cc.Switches {
		// The user may have moved the clone to other work since the plan.
		if gitx.CurrentBranch(ctx, s.Source) != s.Branch {
			continue
		}
		if err := gitx.Switch(ctx, s.Source, s.Base); err != nil {
			errs = append(errs, fmt.Errorf("%s: switching to %s: %w", s.Repo, s.Base, err))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	// git refuses to remove only the worktree with changes, after removing the others and their ignored files.
	for _, w := range cc.Worktrees {
		if _, err := os.Stat(w.Path); err == nil {
			if out, err := gitx.Run(ctx, w.Path, "status", "--porcelain"); err != nil || out != "" {
				errs = append(errs, fmt.Errorf("%s has uncommitted or untracked files: commit or remove them first", w.Path))
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	for _, w := range cc.Worktrees {
		if _, err := os.Stat(w.Path); errors.Is(err, os.ErrNotExist) {
			gitx.Run(ctx, w.Source, "worktree", "prune")
			continue
		}
		if _, err := gitx.Run(ctx, w.Source, "worktree", "remove", w.Path); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	for _, b := range cc.Branches {
		if !gitx.RefExists(ctx, b.Source, "refs/heads/"+b.Branch) {
			continue
		}
		if tip, _ := gitx.Run(ctx, b.Source, "rev-parse", "refs/heads/"+b.Branch); tip != b.SHA {
			errs = append(errs, fmt.Errorf("%s: %s has new commits since it was checked, so it was kept", filepath.Base(b.Repo), b.Branch))
			continue
		}
		if _, err := gitx.Run(ctx, b.Source, "branch", "-D", b.Branch); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	// Listed again, not cc.Files: history, drafts and views written since the plan would keep the folder.
	entries, _ := os.ReadDir(cc.Dir)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(cc.Dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := os.Remove(cc.Dir); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTEMPTY) {
		errs = append(errs, fmt.Errorf("left %s in place: %w", cc.Dir, err))
	}
	// A nested ID's parents go too once empty; a non-empty one fails the remove and stays.
	dir := cc.Dir
	for range strings.Count(cc.Change.ID, "/") {
		dir = filepath.Dir(dir)
		os.Remove(dir)
	}
	return errors.Join(errs...)
}
