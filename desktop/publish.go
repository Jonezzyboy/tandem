package main

import (
	"context"
	"slices"
	"strings"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
)

type PRRequest struct {
	Title          string   `json:"title"`
	Body           string   `json:"body"`
	Reviewers      []string `json:"reviewers"`
	Draft          bool     `json:"draft"`
	Ready          bool     `json:"ready"`
	ForceWithLease bool     `json:"forceWithLease"`
}

func (r PRRequest) options() core.PROptions {
	return core.PROptions{Draft: r.Draft, Ready: r.Ready, ForceWithLease: r.ForceWithLease}
}

type PlanItem struct {
	Repo   string `json:"repo"`
	Name   string `json:"name"`
	Level  int    `json:"level"`
	Action string `json:"action"`
	Ready  bool   `json:"ready"`
	Note   string `json:"note"`
	Error  string `json:"error"`
	Dirty  int    `json:"dirty"`
	URL    string `json:"url"`
}

type PRPreview struct {
	Title string     `json:"title"`
	Items []PlanItem `json:"items"`
}

// apply sets the title, body and reviewers the request gives.
func (r PRRequest) apply(c *change.Change) {
	if t := strings.TrimSpace(core.TrimTitlePrefix(strings.TrimSpace(r.Title), c.ID)); t != "" {
		c.Title = t
	}
	c.Body = r.Body
	c.Reviewers = r.Reviewers
}

func (a *App) prepare(id string, req PRRequest) (*change.Change, string, core.Graph, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, "", core.Graph{}, err
	}
	req.apply(c)
	title, err := core.PRTitle(c, "")
	if err != nil {
		return nil, "", core.Graph{}, err
	}
	g, err := core.BuildGraph(c)
	return c, title, g, err
}

// PlanPRs previews what PublishPRs would do; nothing is pushed or saved.
func (a *App) PlanPRs(id string, req PRRequest) (PRPreview, error) {
	c, title, g, err := a.prepare(id, req)
	if err != nil {
		return PRPreview{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	return preview(title, core.PlanPRs(ctx, c, g, req.options())), nil
}

func (a *App) PublishPRs(id string, req PRRequest) (PRPreview, error) {
	unlock, err := a.claim(id, "publishing PRs")
	if err != nil {
		return PRPreview{}, err
	}
	defer unlock()
	c, title, g, err := a.prepare(id, req)
	if err != nil {
		return PRPreview{}, err
	}
	opts := req.options()
	if all, err := a.store.List(); err == nil {
		opts.Stack = core.Stack(all, c)
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	plans := core.PlanPRs(ctx, c, g, opts)
	core.PublishPRs(ctx, c, plans, title, opts)
	if !slices.ContainsFunc(plans, func(p *core.PRPlan) bool { return p.Err != nil }) {
		a.dropSyncUndo(id)
	}
	err = a.store.Update(id, func(n *change.Change) {
		req.apply(n)
		for i := range n.Legs {
			if l, err := c.Leg(n.Legs[i].Repo); err == nil && l.PR != 0 {
				n.Legs[i].PR, n.Legs[i].PRURL = l.PR, l.PRURL
			}
		}
	})
	if err != nil {
		return PRPreview{}, err
	}
	if openedForReview(plans) {
		go a.moveTicket(id, a.Settings().Jira.OnPRs)
	}
	go a.refresh(id, true)
	return preview(title, plans), nil
}

func preview(title string, plans []*core.PRPlan) PRPreview {
	p := PRPreview{Title: title, Items: []PlanItem{}}
	for _, pl := range plans {
		it := PlanItem{Repo: pl.Leg.Repo, Name: pl.Leg.Name(), Level: pl.Level, Ready: pl.Ready, Note: pl.Note, Dirty: pl.State.Status.Dirty}
		switch pl.Action {
		case core.PRCreate:
			it.Action = "create"
		case core.PRUpdate:
			it.Action = "update"
		default:
			it.Action = "skip"
		}
		if pl.Err != nil {
			it.Error = core.FirstLine(pl.Err.Error())
		}
		if pl.State.PR != nil {
			it.URL = pl.State.PR.URL
		}
		p.Items = append(p.Items, it)
	}
	return p
}
