// Package core computes a change's state from git, GitHub and manifests, and
// carries out its operations. The CLI and the desktop app both render it.
package core

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/graph"
)

type Graph struct {
	Levels map[string]int
	Edges  []graph.Edge
	// Warnings are unreadable manifests; their edges are missing from Edges.
	Warnings []error
}

func BuildGraph(c *change.Change) (Graph, error) {
	var g Graph
	nodes := make([]graph.Node, 0, len(c.Legs))
	names := make([]string, 0, len(c.Legs))
	for _, l := range c.Legs {
		m, err := graph.ReadManifest(l.Dir())
		if err != nil {
			g.Warnings = append(g.Warnings, err)
		}
		nodes = append(nodes, graph.Node{Name: l.Repo, Manifest: m})
		names = append(names, l.Repo)
	}
	g.Edges = graph.Infer(nodes)
	for _, e := range c.Declared {
		g.Edges = append(g.Edges, graph.Edge{From: e.From, To: e.To})
	}
	levels, err := graph.Levels(names, g.Edges)
	if err != nil {
		return g, err
	}
	g.Levels = levels
	return g, nil
}

type LegState struct {
	Leg *change.Leg
	// Branch is the change's branch; Status.Current is what the repo is on.
	Branch    string
	Status    gitx.Status
	StatusErr error
	PR        *gh.PR
	PRErr     error
	// Conflicts are the files a rebase onto the leg's base would clash on.
	Conflicts []string
}

// Snapshot reads every leg's local and, with withPR, GitHub state
// concurrently. A leg's PR number is filled in, or replaced along with its
// PR, so callers should save c after.
func Snapshot(ctx context.Context, c *change.Change, withPR bool) []LegState {
	out := make([]LegState, len(c.Legs))
	var wg sync.WaitGroup
	for i := range c.Legs {
		l := &c.Legs[i]
		out[i].Leg, out[i].Branch = l, c.BranchOf(l)
		wg.Go(func() {
			out[i].Status, out[i].StatusErr = gitx.StatusOf(ctx, l.Dir(), c.BranchOf(l), l.BaseRef)
			if out[i].StatusErr == nil && out[i].Status.Behind > 0 {
				out[i].Conflicts, _ = gitx.Conflicts(ctx, l.Dir(), "refs/heads/"+c.BranchOf(l), l.BaseRef)
			}
		})
		if withPR {
			wg.Go(func() {
				out[i].PR, out[i].PRErr = ViewPR(ctx, c, l)
			})
		}
	}
	wg.Wait()
	for _, s := range out {
		if s.PR != nil && s.Leg.PR != s.PR.Number {
			s.Leg.PR, s.Leg.PRURL = s.PR.Number, s.PR.URL
		}
	}
	return out
}

// ViewPR is the leg's PR. A recorded PR closed without merging, or merged
// before the branch's latest commits, gives way to an open one on the branch,
// as when a PR is closed and opened again or follow-up work gets its own PR.
// With none recorded, a finished PR on the branch counts only if the local
// branch is part of it: a reused branch name can find an older change's PR.
func ViewPR(ctx context.Context, c *change.Change, l *change.Leg) (*gh.PR, error) {
	if l.PR == 0 {
		pr, err := gh.View(ctx, l.Dir(), c.BranchOf(l))
		if err != nil || pr == nil || pr.State == "OPEN" || landed(ctx, l, c.BranchOf(l), pr.HeadRefOid) {
			return pr, err
		}
		return nil, nil
	}
	pr, cached := gh.Cached(ctx, l.PRURL)
	var err error
	if !cached {
		pr, err = gh.View(ctx, l.Dir(), strconv.Itoa(l.PR))
	}
	if err != nil || pr == nil || pr.State == "OPEN" || (pr.State == "MERGED" && landed(ctx, l, c.BranchOf(l), pr.HeadRefOid)) {
		return pr, err
	}
	if open, err := gh.View(ctx, l.Dir(), c.BranchOf(l)); err == nil && open != nil && open.State == "OPEN" {
		return open, nil
	}
	return pr, nil
}

// OnBranch reports whether the repo has the change's branch checked out, which
// anything reading or editing its files needs.
func (s LegState) OnBranch() bool {
	return s.Status.Current == s.Branch
}

// Blockers lists what stands between a leg and merging.
func (s LegState) Blockers() []string {
	if s.PRErr != nil {
		return []string{"couldn't read the PR"}
	}
	if s.PR == nil {
		return []string{"no PR"}
	}
	if s.PR.State == "CLOSED" {
		return []string{"PR closed without merging"}
	}
	if s.PR.State != "OPEN" {
		return nil
	}
	b := readiness(s.PR, true)
	if s.Status.Dirty > 0 && s.OnBranch() {
		b = append(b, "uncommitted changes")
	}
	return b
}

func SortByLevel(states []LegState, levels map[string]int) {
	sort.SliceStable(states, func(i, j int) bool {
		return legLess(states[i].Leg, states[j].Leg, levels)
	})
}

func OrderedLegs(c *change.Change, levels map[string]int) []*change.Leg {
	legs := make([]*change.Leg, len(c.Legs))
	for i := range c.Legs {
		legs[i] = &c.Legs[i]
	}
	sort.SliceStable(legs, func(i, j int) bool { return legLess(legs[i], legs[j], levels) })
	return legs
}

func legLess(a, b *change.Leg, levels map[string]int) bool {
	if la, lb := levels[a.Repo], levels[b.Repo]; la != lb {
		return la < lb
	}
	return a.Repo < b.Repo
}

func FirstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}
