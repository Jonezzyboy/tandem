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

// SwitchRef is a repo that has the change's branch checked out and must move
// to Base before the branch can be deleted.
type SwitchRef struct {
	Repo   string
	Source string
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
	all, err := store.List()
	if err != nil {
		return nil, err
	}
	todo := all
	if len(ids) > 0 {
		todo = slices.DeleteFunc(slices.Clone(all), func(c *change.Change) bool { return !slices.Contains(ids, c.ID) })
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
	for i, c := range todo {
		if kids := stackedOn(all, c); len(kids) > 0 {
			why := strings.Join(kids, ", ") + " still stacked on it"
			if out[i].Ready {
				out[i].Ready, out[i].Reason = false, why
			} else {
				out[i].Reason += "; " + why
			}
		}
	}
	return out, nil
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
			cc.Switches = append(cc.Switches, SwitchRef{Repo: l.Repo, Source: l.Source, Base: l.Base})
		}
		cc.Branches = append(cc.Branches, branchRef(ctx, l, c.BranchOf(l)))
	}
	cc.Files = changeFiles(cc)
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
			cc.Switches = append(cc.Switches, SwitchRef{Repo: l.Repo, Source: l.Source, Base: l.Base})
		}
		if deletable {
			cc.Branches = append(cc.Branches, ref)
		}
	}
	if len(why) > 0 {
		cc.Ready, cc.Reason = false, strings.Join(why, "; ")
	}
	cc.Files = changeFiles(cc)
	return cc
}

func changeFiles(cc CleanCandidate) []string {
	legDirs := map[string]bool{}
	for _, w := range cc.Worktrees {
		legDirs[filepath.Clean(w.Path)] = true
	}
	var files []string
	entries, _ := os.ReadDir(cc.Dir)
	for _, e := range entries {
		p := filepath.Join(cc.Dir, e.Name())
		if !e.IsDir() && !legDirs[p] {
			files = append(files, p)
		}
	}
	return files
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
		if err := gitx.Switch(ctx, s.Source, s.Base); err != nil {
			errs = append(errs, fmt.Errorf("%s: switching to %s: %w", s.Repo, s.Base, err))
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
	for _, f := range cc.Files {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := os.Remove(cc.Dir); err != nil && !errors.Is(err, os.ErrNotExist) {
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
