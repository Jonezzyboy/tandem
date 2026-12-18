package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/jira"
	"github.com/jonezzyboy/tandem/internal/prbody"
)

type PRAction int

const (
	PRSkip PRAction = iota
	PRCreate
	PRUpdate
)

type PRPlan struct {
	Leg    *change.Leg
	Level  int
	State  LegState
	Action PRAction
	// Ready marks an open draft PR ready for review once its body is updated.
	Ready bool
	Note  string
	Err   error
	// pushed lets marking ready go ahead when a later step fails.
	pushed bool
}

type PROptions struct {
	Draft          bool
	Ready          bool
	ForceWithLease bool
	// Stack is the change's line of parts, bottom first; each PR is linked
	// into a GitHub stack with the part it sits on.
	Stack []*change.Change
}

// TitlePrefix leads a change's PR titles: the Jira key in its branch, else its ID.
// A lowercase key counts only when it is the ticket's, as a branch like login-2 reads as one.
func TitlePrefix(c *change.Change) string {
	key, upper := jira.KeyInBranch(c.Branch)
	if t, ok := jira.Parse(c.Ticket); key != "" && (upper || ok && t.Key == key) {
		return key
	}
	return c.ID
}

// PRTitle is title, else the change's title, as "<prefix>: <title>".
func PRTitle(c *change.Change, title string) (string, error) {
	if title == "" {
		title = c.Title
	}
	if title == "" {
		return "", fmt.Errorf("no title: give the change one, e.g. td start %s --title", c.ID)
	}
	prefix := TitlePrefix(c)
	title = TrimTitlePrefix(title, prefix)
	if title == "" {
		return "", fmt.Errorf("no title after %s: give the change one", prefix)
	}
	return prefix + ": " + title, nil
}

// TrimTitlePrefix drops prefix from the start of title when it stands as a
// whole word, so "fixes login" keeps its "fix".
func TrimTitlePrefix(title, prefix string) string {
	rest, ok := strings.CutPrefix(title, prefix)
	if !ok || rest != "" && rest[0] != ' ' && rest[0] != ':' {
		return title
	}
	return strings.TrimLeft(rest, " :")
}

// PlanPRs reads every leg's state and decides, per leg, whether to open a PR,
// refresh an existing one, or leave it. Plans come back in merge order.
func PlanPRs(ctx context.Context, c *change.Change, g Graph, o PROptions) []*PRPlan {
	states := Snapshot(ctx, c, true)
	SortByLevel(states, g.Levels)
	plans := make([]*PRPlan, len(states))
	for i, s := range states {
		p := &PRPlan{Leg: s.Leg, Level: g.Levels[s.Leg.Repo], State: s}
		switch {
		case s.StatusErr != nil:
			p.Err = s.StatusErr
		case s.PRErr != nil:
			p.Err = s.PRErr
		case s.PR != nil && s.PR.State == "MERGED" && landed(ctx, s.Leg, s.Branch, s.PR.HeadRefOid):
			p.Note = "already merged"
		case s.PR != nil && s.PR.State == "OPEN":
			p.Action, p.Note = PRUpdate, "push, refresh related PRs on #"+strconv.Itoa(s.PR.Number)
			if s.PR.BaseRefName != "" && s.PR.BaseRefName != s.Leg.Base {
				p.Note += ", retarget it from " + s.PR.BaseRefName + " to " + s.Leg.Base
			}
			if o.Ready && s.PR.IsDraft {
				p.Ready = true
				p.Note += ", mark ready for review"
			}
		case s.Status.Ahead == 0:
			p.Note = "nothing to open: no commits ahead of " + s.Leg.BaseRef
		case !baseOnOrigin(ctx, s.Leg):
			p.Err = fmt.Errorf("%s isn't on GitHub yet: publish the part it's stacked on first", s.Leg.Base)
		default:
			p.Action, p.Note = PRCreate, fmt.Sprintf("push %d commits, open PR into %s", s.Status.Ahead, s.Leg.Base)
			if o.Draft {
				p.Note += " as draft"
			}
		}
		plans[i] = p
	}
	return plans
}

// PublishPRs carries out the plans: push each acting leg, open missing PRs,
// then rewrite the Related PRs block in every open PR. Failures land in each
// plan's Err; the caller saves c to keep new PR numbers.
func PublishPRs(ctx context.Context, c *change.Change, plans []*PRPlan, title string, o PROptions) {
	var wg sync.WaitGroup
	for _, p := range plans {
		if p.Action == PRSkip || p.Err != nil {
			continue
		}
		wg.Go(func() { publish(ctx, c, p, title, o) })
	}
	wg.Wait()

	var ticket prbody.Ticket
	if r, ok := jira.Parse(c.Ticket); ok {
		ticket = prbody.Ticket{Label: r.Key, URL: r.URL()}
		if c.Title != "" {
			ticket.Label += " · " + c.Title
		}
	}
	var entries []prbody.Entry
	for _, p := range plans {
		switch {
		case p.State.PR != nil && p.State.PR.State != "CLOSED":
			entries = append(entries, prbody.Entry{Level: p.Level, Repo: p.Leg.Repo, Number: p.State.PR.Number, URL: p.State.PR.URL})
		case p.State.PR == nil && p.Leg.PR != 0:
			// gh pr view failed; the saved number keeps the leg in the table.
			entries = append(entries, prbody.Entry{Level: p.Level, Repo: p.Leg.Repo, Number: p.Leg.PR, URL: p.Leg.PRURL})
		}
	}
	for _, p := range plans {
		if p.Action == PRSkip || p.Err != nil || p.State.PR == nil || p.State.PR.State != "OPEN" {
			continue
		}
		wg.Go(func() {
			// An existing PR is read again: the pushes above can take minutes, and an edit made meanwhile must survive.
			if p.Action != PRCreate {
				if pr, err := gh.View(ctx, p.Leg.Dir(), strconv.Itoa(p.State.PR.Number)); err == nil && pr != nil {
					p.State.PR.Body = pr.Body
				}
			}
			updated := prbody.Apply(p.State.PR.Body, prbody.Block(entries, p.State.PR.URL, ticket))
			if updated == p.State.PR.Body {
				return
			}
			if err := gh.EditBody(ctx, p.Leg.Dir(), p.State.PR.Number, updated); err != nil {
				p.Err = err
				return
			}
			p.State.PR.Body = updated
		})
	}
	wg.Wait()

	for _, p := range plans {
		below := stackedOnPR(p, o.Stack)
		if below == 0 || p.Err != nil || p.State.PR == nil || p.State.PR.State != "OPEN" {
			continue
		}
		wg.Go(func() {
			if err := gh.LinkStack(ctx, p.Leg.Dir(), below, p.State.PR.Number); err != nil {
				p.Err = err
			}
		})
	}
	wg.Wait()

	for _, p := range plans {
		if !p.Ready || !p.pushed {
			continue
		}
		wg.Go(func() {
			if err := gh.Ready(ctx, p.Leg.Dir(), p.State.PR.Number); err != nil {
				p.Err = errors.Join(p.Err, err)
				return
			}
			p.State.PR.IsDraft = false
		})
	}
	wg.Wait()
}

// stackedOnPR is the PR of the part p's leg sits on, in the same repo, or 0.
func stackedOnPR(p *PRPlan, line []*change.Change) int {
	for _, x := range line {
		if !x.HasBranch(p.Leg.Base) {
			continue
		}
		if l, err := x.Leg(p.Leg.Repo); err == nil && l.Repo == p.Leg.Repo {
			return l.PR
		}
	}
	return 0
}

// baseOnOrigin reports whether GitHub has the leg's base, which a PR into it
// needs; a repo without origin can't open PRs anyway.
func baseOnOrigin(ctx context.Context, l *change.Leg) bool {
	return !gitx.HasRemote(ctx, l.Dir(), "origin") || gitx.RefExists(ctx, l.Dir(), "refs/remotes/origin/"+l.Base)
}

// PushBranch pushes the change's branch and sets origin as its upstream.
func PushBranch(ctx context.Context, c *change.Change, l *change.Leg, forceWithLease bool) error {
	push := []string{"push", "--quiet", "-u", "origin", c.BranchOf(l)}
	if forceWithLease {
		push = append(push, "--force-with-lease", "--force-if-includes")
	}
	_, err := gitx.Run(ctx, l.Dir(), push...)
	if err != nil && (strings.Contains(err.Error(), "non-fast-forward") || strings.Contains(err.Error(), "fetch first")) {
		return fmt.Errorf("push rejected: branch diverged from origin (after a sync, publish with force-with-lease)")
	}
	return err
}

func publish(ctx context.Context, c *change.Change, p *PRPlan, title string, o PROptions) {
	if err := PushBranch(ctx, c, p.Leg, o.ForceWithLease); err != nil {
		p.Err = err
		return
	}
	p.pushed = true
	if p.Action != PRCreate {
		if pr := p.State.PR; pr != nil && pr.BaseRefName != "" && pr.BaseRefName != p.Leg.Base {
			if err := gh.EditBase(ctx, p.Leg.Dir(), pr.Number, p.Leg.Base); err != nil {
				p.Err = err
				return
			}
			pr.BaseRefName = p.Leg.Base
		}
		return
	}
	n, u, err := gh.Create(ctx, p.Leg.Dir(), gh.CreateOpts{
		Base: p.Leg.Base, Head: c.BranchOf(p.Leg), Title: title, Body: c.Body, Draft: o.Draft, Reviewers: c.Reviewers,
	})
	if err != nil {
		p.Err = err
		return
	}
	p.Leg.PR, p.Leg.PRURL = n, u
	p.State.PR = &gh.PR{Number: n, URL: u, State: "OPEN", Body: c.Body, IsDraft: o.Draft}
}
