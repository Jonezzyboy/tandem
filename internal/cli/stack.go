package cli

import (
	"context"
	"fmt"
	"slices"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/ui"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// runStack starts the next part on top of a change: legs in the parent's
// repos are cut from, and PR'd into, the parent's branch.
func runStack(ctx context.Context, e *env, args []string) error {
	flags := newFlags("stack", "td stack [ID] [repo[:branch]...] [--name N] [--title T]")
	name := flags.String("name", "", "the part's ID and branch (default: the bottom part's branch numbered, as DEV-1-2)")
	title := flags.String("title", "", "the part's title (default: the parent's)")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	parent, rest, err := e.changeFrom(pos)
	if err != nil {
		return err
	}
	if *name == "" {
		if *name, err = core.NextPartName(e.store, parent); err != nil {
			return err
		}
	}
	if err := change.ValidateID(*name); err != nil {
		return err
	}
	repos, branches, err := resolveRepos(e, rest)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		for _, l := range parent.Legs {
			repos = append(repos, workspace.Repo{Name: l.Repo, Path: l.Source})
		}
	}
	c, results, err := core.Start(ctx, e.store, *name, *title, repos, core.StartOptions{Parent: parent.ID, Branches: branches})
	if err != nil {
		return err
	}
	if err := printStart(e, c, results); err != nil {
		return err
	}
	fmt.Fprintln(e.out, e.ui.Dim("  stacked on "+parent.ID+": once its PRs merge, td sync moves this part onto main"))
	return nil
}

// partLabel places c in its stack, as "part 2 of 3 on DEV-1", or "" for a
// change on its own.
func partLabel(all []*change.Change, c *change.Change) string {
	line := core.Stack(all, c)
	if len(line) < 2 {
		return ""
	}
	label := fmt.Sprintf("part %d of %d", slices.Index(line, c)+1, len(line))
	if c.Parent != "" {
		label += " on " + c.Parent
	}
	return label
}

// moveUp moves c's legs off a merged parent before a sync, printing what moved.
func moveUp(ctx context.Context, e *env, c *change.Change) (failed bool, err error) {
	moved := core.MoveUp(ctx, c, core.Ancestors(e.store, c), true)
	if len(moved) == 0 {
		return false, nil
	}
	var rows [][]ui.Cell
	for _, m := range moved {
		mark, msg := ui.Cell{Text: "↑", Color: e.ui.Green}, m.Message
		if m.Err != nil {
			mark, msg, failed = ui.Cell{Text: "✗", Color: e.ui.Orange}, core.FirstLine(m.Err.Error()), true
		} else if !m.Moved {
			mark, failed = ui.Cell{Text: "!", Color: e.ui.Orange}, true
		}
		rows = append(rows, []ui.Cell{mark, ui.Plain(m.Leg.Name()), ui.Plain(msg)})
	}
	e.ui.Table(e.out, "  ", rows)
	return failed, e.store.Update(c.ID, func(n *change.Change) {
		for _, m := range moved {
			if m.Moved {
				if l, err := n.Leg(m.Leg.Repo); err == nil {
					l.Base, l.BaseRef = m.Leg.Base, m.Leg.BaseRef
				}
			}
		}
	})
}
