package core

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/graph"
	"github.com/jonezzyboy/tandem/internal/triage"
	"golang.org/x/mod/modfile"
)

type TrainOptions struct {
	Method string
	Poll   time.Duration
	// CheckTimeout bounds the wait for one leg's CI; MergeTimeout the wait
	// for a merge (a merge queue can hold it) to land.
	CheckTimeout time.Duration
	MergeTimeout time.Duration
	// Settle is how long a PR may show no checks before the
	// repo is taken to have no CI at all.
	Settle  time.Duration
	OnEvent func(TrainEvent)
	// Triage, when set, classifies a leg's failed checks; if every failure is
	// retryable its Actions jobs are rerun, at most Retries times per leg.
	Triage  Triager
	Retries int
}

type Triager interface {
	Classify(ctx context.Context, f triage.Failure) (triage.Verdict, error)
}

func (o *TrainOptions) defaults() {
	if o.Method == "" {
		o.Method = "squash"
	}
	if o.Poll == 0 {
		o.Poll = 20 * time.Second
	}
	if o.CheckTimeout == 0 {
		o.CheckTimeout = 30 * time.Minute
	}
	if o.MergeTimeout == 0 {
		o.MergeTimeout = 15 * time.Minute
	}
	if o.Settle == 0 {
		o.Settle = 90 * time.Second
	}
	if o.OnEvent == nil {
		o.OnEvent = func(TrainEvent) {}
	}
}

type TrainEvent struct {
	Leg    string `json:"leg"`
	Level  int    `json:"level"`
	Phase  string `json:"phase"`
	Detail string `json:"detail"`
	URL    string `json:"url"`
}

type TrainCheck struct {
	Leg      *change.Leg
	Level    int
	PR       *gh.PR
	Merged   bool
	Problems []string
}

// TrainPreflight reports, per leg in merge order, what would stop a train.
// Failing checks are tolerated on legs the train will re-pin (an upstream is
// unmerged, or merged but not yet pinned), since the pin is often the fix.
func TrainPreflight(ctx context.Context, c *change.Change, g Graph) []TrainCheck {
	states := Snapshot(ctx, c, true)
	SortByLevel(states, g.Levels)
	merged := map[string]bool{}
	mergedSHA := map[string]string{}
	// A merged PR whose branch has moved on leaves those commits to merge.
	movedOn := map[string]bool{}
	for _, s := range states {
		if s.PR != nil && s.PR.State == "MERGED" && !landed(ctx, s.Leg, c.BranchOf(s.Leg), s.PR.HeadRefOid) {
			movedOn[s.Leg.Repo] = true
		} else if s.PR != nil && s.PR.State == "MERGED" {
			merged[s.Leg.Repo] = true
			mergedSHA[s.Leg.Repo] = s.PR.MergeSHA()
		}
	}
	repinned := map[string]bool{}
	uncommitted := map[string][]string{}
	for _, e := range goEdges(g) {
		if !merged[e.From] {
			repinned[e.To] = true
			continue
		}
		down, err := c.Leg(e.To)
		if err != nil || merged[e.To] || pinnedTo(ctx, down, e.Dir, e.Via, mergedSHA[e.From], branchTip(ctx, down, c.BranchOf(down))) {
			continue
		}
		repinned[e.To] = true
		if !pinnedTo(ctx, down, e.Dir, e.Via, mergedSHA[e.From], "HEAD") && pinnedTo(ctx, down, e.Dir, e.Via, mergedSHA[e.From], "") {
			uncommitted[e.To] = append(uncommitted[e.To], e.Via)
		}
	}
	dirty := map[string]bool{}
	for _, e := range goEdges(g) {
		if down, err := c.Leg(e.To); err == nil && repinned[e.To] && len(uncommitted[e.To]) == 0 && !ManifestsClean(ctx, down, e.Dir) {
			dirty[e.To] = true
		}
	}
	out := make([]TrainCheck, 0, len(states))
	for _, s := range states {
		tc := TrainCheck{Leg: s.Leg, Level: g.Levels[s.Leg.Repo], PR: s.PR, Merged: merged[s.Leg.Repo]}
		switch {
		case s.PRErr != nil:
			tc.Problems = append(tc.Problems, FirstLine(s.PRErr.Error()))
		case s.PR == nil:
			tc.Problems = append(tc.Problems, "no PR")
		case tc.Merged:
		case movedOn[s.Leg.Repo]:
			tc.Problems = append(tc.Problems, fmt.Sprintf("has commits after merged PR #%d: publish them first", s.PR.Number))
		case s.PR.State != "OPEN":
			tc.Problems = append(tc.Problems, "PR closed without merging")
		default:
			if on := stackedBase(ctx, c, s.Leg); on != "" {
				tc.Problems = append(tc.Problems, "stacked on "+on+": merge that part first, then this leg moves onto its own base")
			}
			tc.Problems = append(tc.Problems, readiness(s.PR, !repinned[s.Leg.Repo])...)
			if len(s.Conflicts) > 0 {
				tc.Problems = append(tc.Problems, conflictProblem(s.Leg.BaseRef, s.Conflicts))
			}
			if mods := uncommitted[s.Leg.Repo]; len(mods) > 0 {
				tc.Problems = append(tc.Problems, "go.mod updated to the merged "+strings.Join(mods, ", ")+" but not committed: commit and push it")
			}
			if dirty[s.Leg.Repo] {
				tc.Problems = append(tc.Problems, "uncommitted go.mod/go.sum changes: commit or discard them so it can be re-pinned")
			}
			if repinned[s.Leg.Repo] {
				if p := unpushedWork(ctx, c, s.Leg); p != "" {
					tc.Problems = append(tc.Problems, p)
				}
				// The re-pin pushes the local branch, which GitHub refuses if the PR moved on without it.
				if s.PR != nil && s.PR.HeadRefOid != "" && !holdsCommit(ctx, s.Leg.Dir(), s.PR.HeadRefOid, "refs/heads/"+s.Branch) {
					tc.Problems = append(tc.Problems, fmt.Sprintf("PR #%d has commits the local branch lacks: pull them first", s.PR.Number))
				}
			}
			if repinned[s.Leg.Repo] && !s.OnBranch() {
				tc.Problems = append(tc.Problems, "on "+orDetached(s.Status.Current)+", not "+s.Branch+": switch so it can be re-pinned")
			} else if !s.OnBranch() {
				if up := hiddenUpstreams(ctx, c, g, s.Leg); len(up) > 0 {
					tc.Problems = append(tc.Problems, "on "+orDetached(s.Status.Current)+", not "+s.Branch+", whose go.mod requires "+
						strings.Join(up, ", ")+": switch so the merge order includes it")
				}
			}
		}
		out = append(out, tc)
	}
	return out
}

// holdsCommit reports whether ref has commit sha; with no ref there is nothing to push.
func holdsCommit(ctx context.Context, dir, sha, ref string) bool {
	if !gitx.RefExists(ctx, dir, ref) {
		return true
	}
	if !haveCommit(ctx, dir, sha) {
		return false
	}
	_, err := gitx.Run(ctx, dir, "merge-base", "--is-ancestor", sha, ref)
	return err == nil
}

// unpushedWork says what the local branch holds beyond origin's, other than
// go.mod and go.sum (which a re-pin may commit itself), since the re-pin
// pushes the branch with it. "" when there is nothing.
func unpushedWork(ctx context.Context, c *change.Change, l *change.Leg) string {
	br := c.BranchOf(l)
	remote, local := "refs/remotes/origin/"+br, "refs/heads/"+br
	if !gitx.RefExists(ctx, l.Dir(), remote) {
		return ""
	}
	if _, err := gitx.Run(ctx, l.Dir(), "merge-base", "--is-ancestor", local, remote); err == nil {
		return ""
	}
	if _, err := gitx.Run(ctx, l.Dir(), "merge-base", "--is-ancestor", remote, local); err != nil {
		return br + " was rebased locally: publish it so the PR has what will merge"
	}
	out, err := gitx.Run(ctx, l.Dir(), "diff", "--name-only", remote, local)
	if err != nil {
		return ""
	}
	var files []string
	for f := range strings.Lines(out) {
		f = strings.TrimSpace(f)
		if base := path.Base(f); f != "" && base != "go.mod" && base != "go.sum" {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return ""
	}
	if more := len(files) - 3; more > 0 {
		files = append(files[:3], fmt.Sprintf("and %d more", more))
	}
	return "unpushed commits change " + strings.Join(files, ", ") + ": push them for review first, since the re-pin pushes the branch"
}

// stackedBase is the parent branch a part's leg still sits on, or "" for a
// leg on its repo's default branch.
func stackedBase(ctx context.Context, c *change.Change, l *change.Leg) string {
	if c.Parent == "" {
		return ""
	}
	if def, err := gitx.DefaultBase(ctx, l.Dir()); err == nil && def.Branch == l.Base {
		return ""
	}
	return l.Base
}

func readiness(pr *gh.PR, checksCount bool) []string {
	var p []string
	if pr.IsDraft {
		p = append(p, "draft")
	}
	switch pr.ReviewDecision {
	case "CHANGES_REQUESTED":
		p = append(p, "changes requested")
	case "REVIEW_REQUIRED":
		p = append(p, "awaiting review")
	}
	if r := pr.Rollup(); checksCount && r.Fail > 0 {
		p = append(p, "failing checks: "+strings.Join(r.Failing, ", "))
	}
	return p
}

// RunTrain merges the change's PRs level by level. After a level lands, each
// downstream Go requirement on it is re-pinned to the merge commit and pushed,
// and that leg merges only once CI has passed on the new head. Legs already
// merged are skipped, so a stopped train resumes where it left off.
func RunTrain(ctx context.Context, c *change.Change, g Graph, o TrainOptions) error {
	o.defaults()
	checks := TrainPreflight(ctx, c, g)
	var problems []string
	for _, tc := range checks {
		for _, p := range tc.Problems {
			problems = append(problems, tc.Leg.Name()+": "+p)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("train cannot start:\n  %s", strings.Join(problems, "\n  "))
	}

	byLevel := map[int][]TrainCheck{}
	var levels []int
	for _, tc := range checks {
		if _, ok := byLevel[tc.Level]; !ok {
			levels = append(levels, tc.Level)
		}
		byLevel[tc.Level] = append(byLevel[tc.Level], tc)
	}
	sort.Ints(levels)

	mergedSHA := map[string]string{}
	expectHead := map[string]string{}
	for _, tc := range checks {
		if tc.Merged {
			mergedSHA[tc.Leg.Repo] = tc.PR.MergeSHA()
		}
	}
	for _, lvl := range levels {
		for _, tc := range byLevel[lvl] {
			l := tc.Leg
			if tc.Merged {
				o.OnEvent(TrainEvent{Leg: l.Name(), Level: lvl, Phase: "skipped", Detail: "already merged", URL: tc.PR.URL})
				continue
			}
			pr, err := waitReady(ctx, c, l, lvl, expectHead[l.Repo], o)
			if err != nil {
				return err
			}
			if pr.State != "MERGED" {
				o.OnEvent(TrainEvent{Leg: l.Name(), Level: lvl, Phase: "merging", Detail: "#" + strconv.Itoa(pr.Number) + " --" + o.Method, URL: pr.URL})
				if err := gh.Merge(ctx, l.Dir(), pr.Number, o.Method, pr.HeadRefOid); err != nil {
					return fmt.Errorf("%s: %w", l.Name(), err)
				}
				if pr, err = waitMerged(ctx, c, l, o); err != nil {
					return err
				}
			}
			mergedSHA[l.Repo] = pr.MergeSHA()
			o.OnEvent(TrainEvent{Leg: l.Name(), Level: lvl, Phase: "merged", Detail: ShortSHA(pr.MergeSHA()), URL: pr.URL})
		}
		if err := pinLevel(ctx, c, g, lvl, mergedSHA, expectHead, o); err != nil {
			return err
		}
	}
	o.OnEvent(TrainEvent{Phase: "done", Detail: "every leg merged"})
	return nil
}

// pinLevel re-points downstream legs at the merge commits of level lvl and
// pushes, recording the pushed head each downstream must show before it merges.
func pinLevel(ctx context.Context, c *change.Change, g Graph, lvl int, mergedSHA, expectHead map[string]string, o TrainOptions) error {
	var downs []string
	byDown := map[string][]graph.Edge{}
	for _, e := range goEdges(g) {
		if g.Levels[e.From] != lvl || mergedSHA[e.To] != "" {
			continue
		}
		if _, seen := byDown[e.To]; !seen {
			downs = append(downs, e.To)
		}
		byDown[e.To] = append(byDown[e.To], e)
	}
	for _, to := range downs {
		down, err := c.Leg(to)
		if err != nil {
			return err
		}
		// Preflight checked this before the wait; work committed since would ride along on the re-pin's push.
		if p := unpushedWork(ctx, c, down); p != "" {
			return fmt.Errorf("%s: %s", down.Name(), p)
		}
		push := false
		var pinned []graph.Edge
		for _, e := range byDown[to] {
			sha := mergedSHA[e.From]
			if sha == "" {
				return fmt.Errorf("%s merged but GitHub reported no merge commit to pin to", e.From)
			}
			// Preflight skipped this leg, so it may be off the branch or have go.mod edits PinTo refuses.
			if pinnedTo(ctx, down, e.Dir, e.Via, sha, branchTip(ctx, down, c.BranchOf(down))) {
				o.OnEvent(TrainEvent{Leg: down.Name(), Level: g.Levels[to], Phase: "pinned", Detail: e.Via + " already at " + ShortSHA(sha)})
				continue
			}
			changed, committed, err := PinTo(ctx, c, down, e.Dir, e.Via, sha, true, fmt.Sprintf("Pin %s to merged %s", e.Via, ShortSHA(sha)))
			if err != nil {
				return err
			}
			// A pin committed earlier but never pushed still has to reach the PR.
			if !changed && unpushed(ctx, c, down) == 0 {
				o.OnEvent(TrainEvent{Leg: down.Name(), Level: g.Levels[to], Phase: "pinned", Detail: e.Via + " already at " + ShortSHA(sha)})
				continue
			}
			push = push || committed || !changed
			pinned = append(pinned, e)
		}
		if push {
			if err := PushBranch(ctx, c, down, false); err != nil {
				var vias []string
				for _, e := range pinned {
					vias = append(vias, e.Via)
				}
				return fmt.Errorf("%s: pinned %s but the push failed: %w", down.Name(), strings.Join(vias, ", "), err)
			}
			head, err := gitx.Run(ctx, down.Dir(), "rev-parse", "refs/heads/"+c.BranchOf(down))
			if err != nil {
				return err
			}
			expectHead[to] = head
		}
		for _, e := range pinned {
			o.OnEvent(TrainEvent{Leg: down.Name(), Level: g.Levels[to], Phase: "pinned", Detail: e.Via + " → " + ShortSHA(mergedSHA[e.From]) + ", pushed"})
		}
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// waitReady polls until the PR can merge: open, on the expected head when one
// was just pushed, CI finished and green, approved (or no review required).
func waitReady(ctx context.Context, c *change.Change, l *change.Leg, lvl int, expectHead string, o TrainOptions) (*gh.PR, error) {
	start := time.Now()
	var onHeadAt time.Time
	announced := false
	retries := 0
	var rerunAt time.Time
	rerun := map[string]bool{}
	for {
		pr, err := ViewPR(ctx, c, l)
		switch {
		case err != nil:
			return nil, fmt.Errorf("%s: %w", l.Name(), err)
		case pr == nil:
			return nil, fmt.Errorf("%s: PR not found", l.Name())
		case pr.State == "MERGED":
			return pr, nil
		case pr.State != "OPEN":
			return nil, fmt.Errorf("%s: PR #%d was closed", l.Name(), pr.Number)
		}
		onHead := expectHead == "" || pr.HeadRefOid == expectHead || builtOn(ctx, l.Dir(), expectHead, pr.HeadRefOid)
		if onHead && onHeadAt.IsZero() {
			onHeadAt = time.Now()
		}
		r := pr.Rollup()
		// GitHub keeps reporting the old failure until a rerun's new job appears.
		awaitingRerun := time.Since(rerunAt) < o.Settle && allRerun(r.FailedChecks, rerun)
		if onHead && r.Fail > 0 && !awaitingRerun {
			note := ""
			if o.Triage != nil && retries < o.Retries {
				var retried bool
				if retried, note = triageFailures(ctx, c, l, lvl, pr, r.FailedChecks, o); retried {
					retries++
					rerunAt = time.Now()
					for _, fc := range r.FailedChecks {
						rerun[fc.DetailsURL] = true
					}
					if err := sleep(ctx, o.Poll); err != nil {
						return nil, err
					}
					continue
				}
			}
			return nil, fmt.Errorf("%s: checks failed on #%d: %s%s", l.Name(), pr.Number, strings.Join(r.Failing, ", "), note)
		}
		// Settle counts from when GitHub shows the pushed head, or a slow push would eat it.
		settled := r.Pass+r.Pending > 0 || (!onHeadAt.IsZero() && time.Since(onHeadAt) > o.Settle)
		if onHead && r.Pending == 0 && settled && !awaitingRerun {
			if p := readiness(pr, true); len(p) > 0 {
				return nil, fmt.Errorf("%s: #%d is not ready: %s", l.Name(), pr.Number, strings.Join(p, ", "))
			}
			return pr, nil
		}
		if !announced {
			detail := fmt.Sprintf("waiting for CI on #%d", pr.Number)
			if !onHead {
				detail = fmt.Sprintf("waiting for GitHub to see the pinned push on #%d", pr.Number)
			}
			o.OnEvent(TrainEvent{Leg: l.Name(), Level: lvl, Phase: "waiting", Detail: detail, URL: pr.URL})
			announced = true
		}
		if time.Since(start) > o.CheckTimeout {
			return nil, fmt.Errorf("%s: gave up waiting for CI on #%d after %s", l.Name(), pr.Number, o.CheckTimeout)
		}
		if err := sleep(ctx, o.Poll); err != nil {
			return nil, err
		}
	}
}

// builtOn reports whether head descends from base, as when someone pushes on
// top of a pin.
func builtOn(ctx context.Context, dir, base, head string) bool {
	if head == "" || !haveCommit(ctx, dir, head) {
		return false
	}
	_, err := gitx.Run(ctx, dir, "merge-base", "--is-ancestor", base, head)
	return err == nil
}

func allRerun(failed []gh.Check, rerun map[string]bool) bool {
	for _, fc := range failed {
		if !rerun[fc.DetailsURL] {
			return false
		}
	}
	return len(failed) > 0
}

// triageFailures reruns the leg's failed Actions jobs only when the model
// judges every failure retryable, since one real failure fails the leg anyway.
// Otherwise it returns the verdicts as a note for the train's error.
func triageFailures(ctx context.Context, c *change.Change, l *change.Leg, lvl int, pr *gh.PR, failed []gh.Check, o TrainOptions) (bool, string) {
	head, _ := gitx.Run(ctx, l.Dir(), "log", "-1", "--format=%s", "refs/heads/"+c.BranchOf(l))
	runs := map[string]bool{}
	var verdicts []string
	retry := true
	for _, fc := range failed {
		name := fc.Name
		if name == "" {
			name = fc.Context
		}
		runID, jobID, ok := gh.ActionsJob(fc.DetailsURL)
		if !ok {
			verdicts = append(verdicts, name+": not a GitHub Actions job")
			retry = false
			continue
		}
		log, err := gh.FailedLog(ctx, l.Dir(), jobID)
		if err != nil {
			verdicts = append(verdicts, name+": "+FirstLine(err.Error()))
			retry = false
			continue
		}
		v, err := o.Triage.Classify(ctx, triage.Failure{Check: name, HeadCommit: head, Log: log})
		if err != nil {
			verdicts = append(verdicts, name+": "+FirstLine(err.Error()))
			retry = false
			continue
		}
		verdicts = append(verdicts, name+": "+v.String())
		retry = retry && v.Retry
		runs[runID] = true
	}
	summary := strings.Join(verdicts, "; ")
	if !retry {
		return false, " (triage: " + summary + ")"
	}
	for runID := range runs {
		if err := gh.RerunFailed(ctx, l.Dir(), runID); err != nil {
			return false, " (triage: " + summary + "; rerun failed: " + FirstLine(err.Error()) + ")"
		}
	}
	o.OnEvent(TrainEvent{Leg: l.Name(), Level: lvl, Phase: "retrying", Detail: summary + ", rerunning failed jobs", URL: pr.URL})
	return true, ""
}

func waitMerged(ctx context.Context, c *change.Change, l *change.Leg, o TrainOptions) (*gh.PR, error) {
	start := time.Now()
	for {
		pr, err := ViewPR(ctx, c, l)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.Name(), err)
		}
		if pr != nil && pr.State == "MERGED" {
			return pr, nil
		}
		if pr != nil && pr.State == "CLOSED" {
			return nil, fmt.Errorf("%s: PR #%d closed instead of merging", l.Name(), pr.Number)
		}
		if time.Since(start) > o.MergeTimeout {
			return nil, errors.New(l.Name() + ": merge did not land in time (a merge queue may still be holding it)")
		}
		if err := sleep(ctx, o.Poll); err != nil {
			return nil, err
		}
	}
}

// hiddenUpstreams are the legs whose Go module l's branch requires but g has
// no edge for. g reads go.mod from disk, so a leg checked out on another
// branch hides a dependency its own branch adds.
func hiddenUpstreams(ctx context.Context, c *change.Change, g Graph, l *change.Leg) []string {
	ref := "refs/heads/" + c.BranchOf(l)
	dirs, err := gitx.Run(ctx, l.Dir(), "ls-tree", "-d", "--name-only", ref)
	if err != nil {
		return nil
	}
	paths := []string{"go.mod"}
	for d := range strings.Lines(dirs) {
		if d = strings.TrimSpace(d); graph.ScanDir(d) {
			paths = append(paths, d+"/go.mod")
		}
	}
	var reqs []*modfile.Require
	for p, data := range catFiles(ctx, l.Dir(), ref, paths) {
		if f, err := modfile.ParseLax(p, []byte(data), nil); err == nil {
			reqs = append(reqs, f.Require...)
		}
	}
	var out []string
	for i := range c.Legs {
		up := &c.Legs[i]
		if up.Repo == l.Repo || slices.ContainsFunc(g.Edges, func(e graph.Edge) bool { return e.From == up.Repo && e.To == l.Repo }) {
			continue
		}
		m, _ := graph.ReadManifest(up.Dir())
		for _, p := range m.Provides {
			if p.Kind == graph.Go && slices.ContainsFunc(reqs, func(r *modfile.Require) bool { return r.Mod.Path == p.Name }) {
				out = append(out, up.Name())
				break
			}
		}
	}
	return out
}

// conflictProblem names up to three of the files a rebase onto base would clash on.
func conflictProblem(base string, files []string) string {
	shown := strings.Join(files[:min(3, len(files))], ", ")
	if len(files) > 3 {
		shown += fmt.Sprintf(" and %d more", len(files)-3)
	}
	return "will conflict with " + base + " on " + shown + ": rebase it by hand first"
}
