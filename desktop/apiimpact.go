package main

import (
	"slices"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

type LegImpact struct {
	Leg       string           `json:"leg"`
	Changes   []core.APIChange `json:"changes"`
	Checked   int              `json:"checked"`
	Consumers []ImpactConsumer `json:"consumers"`
	Error     string           `json:"error"`
}

type ImpactConsumer struct {
	Repo     string     `json:"repo"`
	Dir      string     `json:"dir"`
	Uses     []core.Use `json:"uses"`
	InChange bool       `json:"inChange"`
}

// APIImpact lists, for each leg, the exported Go API its branch removes or
// changes, and the repos in the code folders that still use it.
func (a *App) APIImpact(id string) ([]LegImpact, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	g, _ := core.BuildGraph(c)
	repos := workspace.List(a.codeRoots())
	out := []LegImpact{}
	for _, l := range core.OrderedLegs(c, g.Levels) {
		changes, err := core.APIChanges(a.ctx, l.Dir(), l.BaseRef, c.BranchOf(l))
		if err != nil {
			out = append(out, LegImpact{Leg: l.Name(), Changes: []core.APIChange{}, Consumers: []ImpactConsumer{}, Error: core.FirstLine(err.Error())})
			continue
		}
		if len(changes) == 0 {
			continue
		}
		users, checked := core.FindUses(a.ctx, repos, changes)
		consumers := make([]ImpactConsumer, len(users))
		for i, u := range users {
			consumers[i] = ImpactConsumer{Repo: u.Repo, Dir: u.Dir, Uses: u.Uses, InChange: slices.ContainsFunc(c.Legs, func(x change.Leg) bool { return x.Repo == u.Repo })}
		}
		out = append(out, LegImpact{Leg: l.Name(), Changes: changes, Checked: checked, Consumers: consumers})
	}
	return out, nil
}
