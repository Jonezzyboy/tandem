package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/ui"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

func runStart(ctx context.Context, e *env, args []string) error {
	flags := newFlags("start", "td start <ID> [repo[:branch]...] [--existing] [--title T] [--worktree]")
	title := flags.String("title", "", "change title, used for PR titles")
	worktree := flags.Bool("worktree", false, "give each repo a worktree under the change instead of checking the branch out in its clone")
	existing := flags.Bool("existing", false, "also take in every repo that already has a branch named <ID>")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 || len(pos) < 2 && !*existing {
		flags.Usage()
		return errReported
	}
	id := pos[0]
	if err := change.ValidateID(id); err != nil {
		return err
	}
	repos, branches, err := resolveRepos(e, pos[1:])
	if err != nil {
		return err
	}
	if *existing {
		if repos, err = withExisting(ctx, e, id, repos, nil); err != nil {
			return err
		}
	}
	c, results, err := core.Start(ctx, e.store, id, *title, repos, core.StartOptions{Worktrees: *worktree, Branches: branches})
	if err != nil {
		return err
	}
	if *worktree && !c.Worktrees {
		fmt.Fprintln(e.out, e.ui.Orange("  "+c.ID+" already uses branches in the clones; --worktree only applies when a change is created"))
	}
	return printStart(e, c, results)
}

// runAdd puts more repos into an existing change: each gets the change's
// branch, or the one named after a colon, and the merge order is recomputed
// with them in it.
func runAdd(ctx context.Context, e *env, args []string) error {
	flags := newFlags("add", "td add [ID] [repo[:branch]...] [--existing]")
	existing := flags.Bool("existing", false, "also add every repo that already has the change's branch")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	c, rest, err := e.changeFrom(pos)
	if err != nil {
		return err
	}
	if len(rest) == 0 && !*existing {
		flags.Usage()
		return errReported
	}
	repos, branches, err := resolveRepos(e, rest)
	if err != nil {
		return err
	}
	if *existing {
		if repos, err = withExisting(ctx, e, c.Branch, repos, c); err != nil {
			return err
		}
		if len(repos) == 0 {
			fmt.Fprintln(e.out, e.ui.Dim("  every repo with branch "+c.Branch+" is already in "+c.ID))
			return nil
		}
	}
	c, results, err := core.Start(ctx, e.store, c.ID, "", repos, core.StartOptions{Branches: branches})
	if err != nil {
		return err
	}
	if err := printStart(e, c, results); err != nil {
		return err
	}
	for _, r := range results {
		if !r.Existing && r.Err == nil {
			fmt.Fprintln(e.out, e.ui.Dim("  run td pr to open its PR and refresh the merge order in the others"))
			break
		}
	}
	return nil
}

// withExisting appends every clone under the roots that has branch, skipping
// repos already named or already legs of c.
func withExisting(ctx context.Context, e *env, branch string, repos []workspace.Repo, c *change.Change) ([]workspace.Repo, error) {
	have := map[string]bool{}
	for _, r := range repos {
		have[r.Name] = true
	}
	if c != nil {
		for _, l := range c.Legs {
			have[l.Repo] = true
		}
	}
	found := core.FindBranch(ctx, workspace.List(e.roots), branch)
	if len(found) == 0 && len(repos) == 0 {
		return nil, fmt.Errorf("no repo under %s has a branch named %s", strings.Join(e.roots, ", "), branch)
	}
	for _, b := range found {
		if !have[b.Repo.Name] {
			repos = append(repos, b.Repo)
		}
	}
	return repos, nil
}

// resolveRepos finds each named repo; "repo:branch" also gives it its own
// branch, keyed by the repo's full name. Git refuses ':' in branch names.
func resolveRepos(e *env, names []string) ([]workspace.Repo, map[string]string, error) {
	var repos []workspace.Repo
	branches := map[string]string{}
	for _, a := range names {
		name, branch, _ := strings.Cut(a, ":")
		r, err := workspace.Resolve(e.roots, name)
		if err != nil {
			return nil, nil, err
		}
		repos = append(repos, r)
		if branch != "" {
			branches[r.Name] = branch
		}
	}
	return repos, branches, nil
}

func printStart(e *env, c *change.Change, results []core.AddResult) error {
	failed := 0
	var rows [][]ui.Cell
	for _, res := range results {
		switch {
		case res.Existing:
			rows = append(rows, []ui.Cell{{Text: "•", Color: e.ui.Dim}, ui.Plain(res.Repo.Name), {Text: "already in " + c.ID, Color: e.ui.Dim}})
		case res.Err != nil:
			failed++
			rows = append(rows, []ui.Cell{{Text: "✗", Color: e.ui.Orange}, ui.Plain(res.Repo.Name), {Text: res.Err.Error(), Color: e.ui.Orange}})
		default:
			note := "branch " + c.BranchOf(&res.Leg)
			if !res.Created {
				note += " (existing)"
			}
			switch {
			case res.Leg.Worktree != "":
				note += ", worktree " + res.Leg.Worktree
			case res.Switched:
				note += ", checked out"
			}
			cells := []ui.Cell{{Text: "✓", Color: e.ui.Green}, ui.Plain(res.Leg.Repo), ui.Plain(note)}
			if res.Warning != "" {
				cells[0] = ui.Cell{Text: "!", Color: e.ui.Orange}
				cells = append(cells, ui.Cell{Text: res.Warning, Color: e.ui.Orange})
			}
			rows = append(rows, cells)
		}
	}
	if c.Title != "" {
		fmt.Fprintf(e.out, "%s  %s\n", e.ui.Bold(c.ID), c.Title)
	} else {
		fmt.Fprintln(e.out, e.ui.Bold(c.ID))
	}
	e.ui.Table(e.out, "  ", rows)
	if len(c.Legs) > 0 {
		printEdges(e, c)
	}
	if failed > 0 {
		return errReported
	}
	return nil
}

func printEdges(e *env, c *change.Change) {
	g, err := core.BuildGraph(c)
	for _, w := range g.Warnings {
		fmt.Fprintf(e.out, "  %s %v\n", e.ui.Orange("warning"), w)
	}
	if err != nil {
		fmt.Fprintf(e.out, "  %s %v\n", e.ui.Orange("graph"), err)
		return
	}
	downstream := map[string][]string{}
	for _, edge := range g.Edges {
		d := filepath.Base(edge.To)
		if !slices.Contains(downstream[edge.From], d) {
			downstream[edge.From] = append(downstream[edge.From], d)
		}
	}
	if len(downstream) == 0 {
		fmt.Fprintln(e.out, e.ui.Dim("  edges    none found: legs can merge in any order (declare one with td link)"))
		return
	}
	var parts []string
	for from, tos := range downstream {
		sort.Strings(tos)
		parts = append(parts, filepath.Base(from)+" → "+strings.Join(tos, ", "))
	}
	sort.Strings(parts)
	fmt.Fprintln(e.out, e.ui.Dim("  edges    "+strings.Join(parts, " · ")))
}
