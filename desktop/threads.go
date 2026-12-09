package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/jira"
)

type LegThreads struct {
	Leg     string      `json:"leg"`
	PR      int         `json:"pr"`
	URL     string      `json:"url"`
	Title   string      `json:"title"`
	Threads []gh.Thread `json:"threads"`
	Error   string      `json:"error"`
}

// ReviewThreads lists the review threads on each leg's PR, in merge order.
func (a *App) ReviewThreads(id string) ([]LegThreads, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	g, _ := core.BuildGraph(c)
	legs := core.OrderedLegs(c, g.Levels)
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	out := make([]LegThreads, len(legs))
	var wg sync.WaitGroup
	for i, l := range legs {
		wg.Go(func() {
			lt := LegThreads{Leg: l.Name(), Threads: []gh.Thread{}}
			defer func() { out[i] = lt }()
			pr, err := core.ViewPR(ctx, c, l)
			if err != nil {
				lt.Error = core.FirstLine(err.Error())
				return
			}
			if pr == nil {
				return
			}
			lt.PR, lt.URL, lt.Title = pr.Number, pr.URL, pr.Title
			threads, err := gh.Threads(ctx, l.Dir(), pr.Number)
			if err != nil {
				lt.Error = core.FirstLine(err.Error())
				return
			}
			if threads != nil {
				lt.Threads = threads
			}
		})
	}
	wg.Wait()
	return out, nil
}

var resolveReasons = map[string]bool{"ADDRESSED": true, "WONT_FIX": true, "INVALID": true}

// ReplyThread replies to a review thread when reply isn't empty, then resolves
// it with reason when one is given.
func (a *App) ReplyThread(id, leg, threadID, reply, reason string) error {
	if reason != "" && !resolveReasons[reason] {
		return fmt.Errorf("unknown resolution %q", reason)
	}
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	l, err := c.Leg(leg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	if reply = strings.TrimSpace(reply); reply != "" {
		if err := gh.ReplyThread(ctx, l.Dir(), threadID, reply); err != nil {
			return err
		}
	}
	if reason != "" {
		return gh.ResolveThread(ctx, l.Dir(), threadID, reason)
	}
	return nil
}

type RaiseRequest struct {
	ThreadID string `json:"threadId"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Author   string `json:"author"`
	Body     string `json:"body"`
	URL      string `json:"url"`
}

// RaiseThread files a review comment as a Bug in the change's Jira project,
// replies with its key and resolves the thread as won't fix.
func (a *App) RaiseThread(id, leg string, r RaiseRequest) (string, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return "", err
	}
	l, err := c.Leg(leg)
	if err != nil {
		return "", err
	}
	ticket, ok := jira.Parse(c.Ticket)
	if !ok {
		return "", errors.New("the change has no Jira ticket to raise the bug next to")
	}
	project, _, _ := strings.Cut(ticket.Key, "-")
	summary := core.FirstLine(strings.TrimSpace(r.Body))
	if len([]rune(summary)) > 120 {
		summary = string([]rune(summary)[:119]) + "…"
	}
	where := r.Path
	if r.Line > 0 {
		where = fmt.Sprintf("%s:%d", r.Path, r.Line)
	}
	desc := fmt.Sprintf("%s\n\nRaised from %s's review comment on %s (%s), out of scope for %s.\n%s",
		strings.TrimSpace(r.Body), r.Author, l.Repo, where, ticket.Key, r.URL)
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	jc := a.jiraClient()
	n := jira.NewIssue{Project: project, Type: "Bug", Summary: summary, Description: desc, Components: []string{l.Repo}}
	bug, err := jc.Create(ctx, ticket.Site, n)
	if componentRejected(err) {
		n.Components = nil
		bug, err = jc.Create(ctx, ticket.Site, n)
	}
	if err != nil {
		return "", err
	}
	reply := fmt.Sprintf("Out of scope for this PR, raised as [%s](%s).", bug.Key, bug.URL())
	if err := a.ReplyThread(id, leg, r.ThreadID, reply, "WONT_FIX"); err != nil {
		return bug.Key, fmt.Errorf("raised %s, but replying on GitHub failed: %w", bug.Key, err)
	}
	a.activity(id, fmt.Sprintf("%s: raised review comment as %s", l.Name(), bug.Key), "muted")
	return bug.Key, nil
}

// componentRejected reports whether Jira refused an issue for its component,
// which not every repo has. Any other error may have filed the issue anyway.
func componentRejected(err error) bool {
	return err != nil && strings.Contains(err.Error(), "components: ")
}
