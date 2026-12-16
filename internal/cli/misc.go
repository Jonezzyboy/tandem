package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/ui"
)

func runLink(ctx context.Context, e *env, args []string) error {
	flags := newFlags("link", "td link [ID] <upstream> <downstream>")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	c, rest, err := e.changeFrom(pos)
	if err != nil {
		return err
	}
	if len(rest) != 2 {
		flags.Usage()
		return errReported
	}
	err = e.store.Edit(c.ID, func(n *change.Change) error {
		up, err := n.Leg(rest[0])
		if err != nil {
			return err
		}
		down, err := n.Leg(rest[1])
		if err != nil {
			return err
		}
		n.AddDeclared(change.Edge{From: up.Repo, To: down.Repo})
		_, err = core.BuildGraph(n)
		c = n
		return err
	})
	if err != nil {
		return err
	}
	printEdges(e, c)
	return nil
}

func runPath(ctx context.Context, e *env, args []string) error {
	flags := newFlags("path", "td path [ID] [leg]")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	c, rest, err := e.changeFrom(pos)
	if err != nil {
		return err
	}
	switch len(rest) {
	case 0:
		fmt.Fprintln(e.out, e.store.Dir(c.ID))
	case 1:
		l, err := c.Leg(rest[0])
		if err != nil {
			return err
		}
		fmt.Fprintln(e.out, l.Dir())
	default:
		flags.Usage()
		return errReported
	}
	return nil
}

func runList(ctx context.Context, e *env, args []string) error {
	flags := newFlags("list", "td list")
	if _, err := parseArgs(flags, args); err != nil {
		return err
	}
	all, err := e.store.List()
	if len(all) == 0 {
		if err == nil {
			fmt.Fprintln(e.out, "no changes yet: run td start <ID> <repo>...")
		}
		return err
	}
	var rows [][]ui.Cell
	for _, c := range all {
		rows = append(rows, []ui.Cell{
			{Text: c.ID, Color: e.ui.Bold}, ui.Plain(strconv.Itoa(len(c.Legs)) + " legs"), ui.Plain(c.Title), {Text: partLabel(all, c), Color: e.ui.Dim},
		})
	}
	e.ui.Table(e.out, "", rows)
	return err
}

func runSwitch(ctx context.Context, e *env, args []string) error {
	flags := newFlags("switch", "td switch [ID] [--base]")
	toBase := flags.Bool("base", false, "check out each repo's base branch instead")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	c, err := e.onlyChange(pos)
	if err != nil {
		return err
	}
	failed := false
	var rows [][]ui.Cell
	for _, r := range core.Switch(ctx, c, *toBase) {
		if r.Skipped {
			rows = append(rows, []ui.Cell{{Text: "•", Color: e.ui.Dim}, ui.Plain(r.Leg.Name()), {Text: "worktree, always on " + r.To, Color: e.ui.Dim}})
			continue
		}
		if r.Err != nil {
			failed = true
			rows = append(rows, []ui.Cell{{Text: "✗", Color: e.ui.Orange}, ui.Plain(r.Leg.Name()), {Text: "stayed put: " + core.FirstLine(r.Err.Error()), Color: e.ui.Orange}})
			continue
		}
		rows = append(rows, []ui.Cell{{Text: "✓", Color: e.ui.Green}, ui.Plain(r.Leg.Name()), ui.Plain("on " + r.To)})
	}
	e.ui.Table(e.out, "  ", rows)
	if failed {
		return errReported
	}
	return nil
}

func runBranch(ctx context.Context, e *env, args []string) error {
	flags := newFlags("branch", "td branch [ID] [repo:]<branch>")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	c, rest, err := e.changeFrom(pos)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		flags.Usage()
		return errReported
	}
	if repo, branch, ok := strings.Cut(rest[0], ":"); ok {
		l, err := c.Leg(repo)
		if err != nil {
			return err
		}
		if err := core.SetLegBranch(ctx, c, l, branch); err != nil {
			return err
		}
		if err := e.store.SaveBranch(c); err != nil {
			return err
		}
		fmt.Fprintf(e.out, "  %s %s in %s is on branch %s\n", e.ui.Green("✓"), l.Name(), c.ID, c.BranchOf(l))
		return nil
	}
	if err := core.SetBranch(ctx, c, rest[0]); err != nil {
		return err
	}
	if err := e.store.SaveBranch(c); err != nil {
		return err
	}
	fmt.Fprintf(e.out, "  %s %s is on branch %s\n", e.ui.Green("✓"), c.ID, c.Branch)
	return nil
}

func runRemove(ctx context.Context, e *env, args []string) error {
	flags := newFlags("remove", "td remove [ID] <leg>...")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	c, rest, err := e.changeFrom(pos)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		flags.Usage()
		return errReported
	}
	var removed []change.Leg
	err = e.store.Edit(c.ID, func(n *change.Change) error {
		for _, name := range rest {
			l, err := n.RemoveLeg(name)
			if err != nil {
				return err
			}
			removed = append(removed, l)
		}
		c = n
		return nil
	})
	if err != nil {
		return err
	}
	for _, l := range removed {
		fmt.Fprintf(e.out, "  %s %s removed from %s %s\n", e.ui.Green("✓"), l.Repo, c.ID,
			e.ui.Dim("(branch "+c.BranchOf(&l)+" is left in "+l.Dir()+")"))
	}
	if len(c.Legs) > 0 {
		printEdges(e, c)
	}
	return nil
}

func runUnlink(ctx context.Context, e *env, args []string) error {
	flags := newFlags("unlink", "td unlink [ID] <upstream> <downstream>")
	pos, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	c, rest, err := e.changeFrom(pos)
	if err != nil {
		return err
	}
	if len(rest) != 2 {
		flags.Usage()
		return errReported
	}
	err = e.store.Edit(c.ID, func(n *change.Change) error {
		up, err := n.Leg(rest[0])
		if err != nil {
			return err
		}
		down, err := n.Leg(rest[1])
		if err != nil {
			return err
		}
		if !n.RemoveDeclared(change.Edge{From: up.Repo, To: down.Repo}) {
			return fmt.Errorf("%s → %s is not a declared edge: inferred ones come from manifests and go when the dependency does", up.Name(), down.Name())
		}
		c = n
		return nil
	})
	if err != nil {
		return err
	}
	printEdges(e, c)
	return nil
}
