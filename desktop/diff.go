package main

import "github.com/jonezzyboy/tandem/internal/core"

type LegDiff struct {
	Leg   string          `json:"leg"`
	Level int             `json:"level"`
	Files []core.FileDiff `json:"files"`
	Error string          `json:"error"`
}

// ChangeDiff is every leg's committed diff against its base, in merge order.
func (a *App) ChangeDiff(id string) ([]LegDiff, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	g, _ := core.BuildGraph(c)
	legs := core.OrderedLegs(c, g.Levels)
	out := make([]LegDiff, len(legs))
	for i, l := range legs {
		files, err := core.LegDiff(a.ctx, c, l)
		d := LegDiff{Leg: l.Name(), Level: g.Levels[l.Repo], Files: files}
		if err != nil {
			d.Error = core.FirstLine(err.Error())
		}
		if d.Files == nil {
			d.Files = []core.FileDiff{}
		}
		out[i] = d
	}
	return out, nil
}
