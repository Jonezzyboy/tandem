package main

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
)

type InboxItem struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Author    string    `json:"author"`
	Draft     bool      `json:"draft"`
	UpdatedAt time.Time `json:"updatedAt"`
	ChangeID  string    `json:"changeId"`
}

type Inbox struct {
	Review      []InboxItem `json:"review"`
	Mine        []InboxItem `json:"mine"`
	ReviewError string      `json:"reviewError"`
	MineError   string      `json:"mineError"`
	// Blocked are organizations whose private PRs GitHub leaves out of the
	// search, because they haven't approved Tandem's OAuth app.
	Blocked   []string  `json:"blocked"`
	FetchedAt time.Time `json:"fetchedAt"`
}

// Inbox returns review requests (longest waiting first) and your open PRs,
// each tagged with the change it belongs to when Tandem tracks it.
func (a *App) Inbox(force bool) Inbox {
	a.mu.Lock()
	cached, at := a.inbox, a.inboxAt
	a.mu.Unlock()
	if cached != nil && !force && time.Since(at) < inboxStale {
		return *cached
	}
	return a.fetchInbox()
}

// inboxRun is one inbox fetch; in is set once done closes.
type inboxRun struct {
	done chan struct{}
	in   Inbox
}

// fetchInbox reads the inbox from GitHub, or waits for the fetch already doing so.
func (a *App) fetchInbox() Inbox {
	a.mu.Lock()
	run := a.inboxRun
	if run != nil {
		a.mu.Unlock()
		<-run.done
		return run.in
	}
	run = &inboxRun{done: make(chan struct{})}
	a.inboxRun = run
	a.mu.Unlock()

	run.in = a.readInbox()
	a.mu.Lock()
	current := a.inboxRun == run
	if current {
		a.inboxRun = nil
		a.inbox, a.inboxAt = &run.in, run.in.FetchedAt
	}
	a.mu.Unlock()
	close(run.done)
	if current {
		a.notify(a.newReviewRequests(run.in)...)
		a.emit("inbox", run.in)
	}
	return run.in
}

// forgetInbox drops the inbox when the account or the changes it was read with
// are replaced, along with the result of a fetch still running.
func (a *App) forgetInbox() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.inbox, a.reviewBase, a.inboxRun = nil, nil, nil
	a.inboxAt = time.Time{}
}

func (a *App) readInbox() Inbox {
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	var in Inbox
	var review, mine []gh.SearchPR
	var reviewErr, mineErr error
	var wg sync.WaitGroup
	// Sorted, so a list cut short at the limit keeps the same PRs from one fetch to the next.
	wg.Go(func() { review, reviewErr = gh.Search(ctx, "--review-requested=@me", "--state=open", "--sort=updated") })
	wg.Go(func() { mine, mineErr = gh.Search(ctx, "--author=@me", "--state=open", "--sort=updated") })
	wg.Wait()
	owners := map[string]string{}
	all, _ := a.store.List()
	for _, c := range all {
		for _, l := range c.Legs {
			if l.PRURL != "" {
				owners[l.PRURL] = c.ID
			}
		}
	}
	convert := func(prs []gh.SearchPR) []InboxItem {
		out := make([]InboxItem, 0, len(prs))
		for _, p := range prs {
			out = append(out, InboxItem{
				Repo: p.Repository.NameWithOwner, Number: p.Number, Title: p.Title, URL: p.URL,
				Author: p.Author.Login, Draft: p.IsDraft, UpdatedAt: p.UpdatedAt, ChangeID: owners[p.URL],
			})
		}
		return out
	}
	in.Review, in.Mine = convert(review), convert(mine)
	sort.Slice(in.Review, func(i, j int) bool { return in.Review[i].UpdatedAt.Before(in.Review[j].UpdatedAt) })
	sort.Slice(in.Mine, func(i, j int) bool { return in.Mine[i].UpdatedAt.After(in.Mine[j].UpdatedAt) })
	if reviewErr != nil {
		in.ReviewError = core.FirstLine(reviewErr.Error())
	}
	if mineErr != nil {
		in.MineError = core.FirstLine(mineErr.Error())
	}
	in.Blocked = gh.BlockedOrgs(ctx)
	in.FetchedAt = time.Now()
	return in
}
