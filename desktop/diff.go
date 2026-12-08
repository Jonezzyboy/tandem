package main

import "github.com/jonezzyboy/tandem/internal/core"

type LegDiff struct {
	Leg   string     `json:"leg"`
	Level int        `json:"level"`
	Files []FileDiff `json:"files"`
	Error string     `json:"error"`
}

type FileDiff struct {
	Path     string `json:"path"`
	Added    int    `json:"added"`
	Deleted  int    `json:"deleted"`
	Patch    string `json:"patch"`
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"tooLarge"`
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
		d := LegDiff{Leg: l.Name(), Level: g.Levels[l.Repo], Files: []FileDiff{}}
		files, err := core.LegDiff(a.ctx, c, l)
		if err != nil {
			d.Error = core.FirstLine(err.Error())
		}
		for _, f := range files {
			d.Files = append(d.Files, FileDiff{Path: f.Path, Added: f.Added, Deleted: f.Deleted, Patch: f.Patch, Binary: f.Binary, TooLarge: f.TooLarge})
		}
		out[i] = d
	}
	return out, nil
}
