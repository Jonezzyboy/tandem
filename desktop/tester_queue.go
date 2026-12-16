package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/jira"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

const queueTTL = time.Minute

type TestPR struct {
	Repo    string `json:"repo"`
	Branch  string `json:"branch"`
	Number  int    `json:"number"`
	URL     string `json:"url"`
	Draft   bool   `json:"draft"`
	Author  string `json:"author"`
	Updated string `json:"updated"`
	Pass    int    `json:"pass"`
	Fail    int    `json:"fail"`
	Pending int    `json:"pending"`
	// Merged means the branch's work is now on Branch, the PR's base.
	Merged bool `json:"merged"`
}

type QueueItem struct {
	Key      string `json:"key"`
	URL      string `json:"url"`
	Summary  string `json:"summary"`
	Status   string `json:"status"`
	Type     string `json:"type"`
	Priority string `json:"priority"`
	Assignee string `json:"assignee"`
	Updated  string `json:"updated"`
	// StatusSince is when the ticket moved into Status, or empty when Jira
	// didn't say.
	StatusSince string   `json:"statusSince"`
	PRs         []TestPR `json:"prs"`
	// PRsLoaded is false until GitHub has been searched for the ticket's PRs.
	PRsLoaded bool `json:"prsLoaded"`
}

type TesterQueue struct {
	Items    []QueueItem `json:"items"`
	Statuses []string    `json:"statuses"`
	// Setup names what's missing before the queue can be read; Error is any
	// other failure.
	Setup string `json:"setup"`
	Error string `json:"error"`
	// At is when Jira was read; Loading is true while PRs are still being found.
	At      string `json:"at"`
	Loading bool   `json:"loading"`
	PRError string `json:"prError"`
}

func (a *App) jiraClient() jira.Client {
	s := a.Settings().Jira
	return jira.Client{Site: s.Site, Email: s.Email, Token: jiraToken(s.Email)}
}

// owners are the GitHub owners cloned under the roots: PRs are looked for in
// them only, so same-named branches elsewhere on GitHub don't show up.
func (a *App) owners() []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range workspace.List(a.codeRoots()) {
		owner, _, _ := strings.Cut(r.Name, "/")
		if o := strings.ToLower(owner); !seen[o] {
			seen[o] = true
			out = append(out, owner)
		}
	}
	return out
}

const openPRsTTL = time.Minute

// openPRs lists the open PRs in every owner, one query per owner (a query
// naming an owner GitHub doesn't know finds nothing at all), cached for a
// minute. When some owners fail it returns what it found with their error,
// uncached, so a flaky read isn't served as complete for the next minute.
func (a *App) openPRs(ctx context.Context) ([]gh.OpenPR, error) {
	a.mu.Lock()
	if a.prs != nil && time.Since(a.prsAt) < openPRsTTL {
		prs := a.prs
		a.mu.Unlock()
		return prs, nil
	}
	a.mu.Unlock()
	owners := a.owners()
	found := make([][]gh.OpenPR, len(owners))
	errs := make([]error, len(owners))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, o := range owners {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			found[i], errs[i] = gh.OpenPRs(ctx, o)
		})
	}
	wg.Wait()
	var all []gh.OpenPR
	for i := range owners {
		all = append(all, found[i]...)
	}
	if err := errors.Join(errs...); err != nil {
		return all, err
	}
	a.mu.Lock()
	a.prs, a.prsAt = all, time.Now()
	a.mu.Unlock()
	return all, nil
}

// mentions reports whether s names key on its own: DEV-12 in "DEV-12",
// "DEV-12-fix-prices" or "feature/DEV-12", not in "DEV-120".
func mentions(s, key string) bool {
	s, key = strings.ToUpper(s), strings.ToUpper(key)
	for i := 0; ; {
		j := strings.Index(s[i:], key)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(key)
		before := start == 0 || !isWordByte(s[start-1])
		after := end == len(s) || !(s[end] >= '0' && s[end] <= '9')
		if before && after {
			return true
		}
		i = start + 1
	}
}

func isWordByte(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

// prsFor picks key's PRs out of all: those whose branch or title names it,
// each repo's best match first.
func prsFor(all []gh.OpenPR, key string) []TestPR {
	out := []TestPR{}
	for _, p := range all {
		if !mentions(p.Branch, key) && !mentions(p.Title, key) {
			continue
		}
		t := TestPR{Repo: p.Repo, Branch: p.Branch, Number: p.Number, URL: p.URL, Draft: p.Draft, Author: p.Author, Updated: p.Updated.Format(time.RFC3339)}
		switch p.CI {
		case "SUCCESS":
			t.Pass = 1
		case "FAILURE", "ERROR":
			t.Fail = 1
		case "PENDING", "EXPECTED":
			t.Pending = 1
		}
		out = append(out, t)
	}
	rank := func(p TestPR) int {
		switch {
		case strings.EqualFold(p.Branch, key):
			return 0
		case mentions(p.Branch, key):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(x, y TestPR) int {
		return cmp.Or(strings.Compare(x.Repo, y.Repo), cmp.Compare(rank(x), rank(y)))
	})
	return out
}

// TesterQueue lists tickets in the statuses to test. Jira answers quickly, so
// it returns those at once and finds their PRs in the background, emitting
// "tester-queue" as each ticket's arrive. It is cached for a minute unless
// force is set.
func (a *App) TesterQueue(force bool) TesterQueue {
	a.mu.Lock()
	if !force && a.queue != nil && (a.queue.Loading || time.Since(a.queueAt) < queueTTL) {
		q := cloneQueue(*a.queue)
		a.mu.Unlock()
		return q
	}
	a.queueGen++
	gen := a.queueGen
	a.mu.Unlock()
	q := a.readTickets()
	q.Loading = len(q.Items) > 0
	a.mu.Lock()
	if gen == a.queueGen {
		a.queue, a.queueAt = &q, time.Now()
	}
	a.mu.Unlock()
	if q.Loading {
		go a.fillPRs(gen)
	}
	return cloneQueue(q)
}

func cloneQueue(q TesterQueue) TesterQueue {
	q.Items = slices.Clone(q.Items)
	return q
}

func (a *App) readTickets() TesterQueue {
	s := a.Settings()
	q := TesterQueue{Items: []QueueItem{}, Statuses: s.Tester.Statuses, At: time.Now().Format(time.RFC3339)}
	switch {
	case s.Jira.Site == "":
		q.Setup = "Add your Jira site in Settings to see tickets ready to test."
		return q
	case s.Jira.Email == "" || jiraToken(s.Jira.Email) == "":
		q.Setup = "Connect Jira in Settings to see tickets ready to test."
		return q
	case len(s.Tester.Statuses) == 0:
		q.Setup = "Choose which Jira statuses mean a ticket is ready to test, in Settings."
		return q
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	issues, err := a.jiraClient().Search(ctx, s.Jira.Site, jira.StatusJQL(s.Tester.Statuses))
	if err != nil {
		q.Error = err.Error()
		return q
	}
	for _, is := range issues {
		it := QueueItem{Key: is.Key, URL: jira.Ref{Site: s.Jira.Site, Key: is.Key}.URL(), Summary: is.Summary, Status: is.Status,
			Type: is.Type, Priority: is.Priority, Assignee: is.Assignee, PRs: []TestPR{}}
		if !is.Updated.IsZero() {
			it.Updated = is.Updated.Format(time.RFC3339)
		}
		if !is.StatusSince.IsZero() {
			it.StatusSince = is.StatusSince.Format(time.RFC3339)
		}
		q.Items = append(q.Items, it)
	}
	return q
}

// fillPRs matches each ticket to its PRs and folds them into the cached
// queue gen, unless a newer read has replaced it.
func (a *App) fillPRs(gen int) {
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	all, err := a.openPRs(ctx)
	a.updateQueue(gen, func(q *TesterQueue) {
		q.Loading = false
		if err != nil {
			q.PRError = "Couldn't read all PRs from GitHub: " + core.FirstLine(err.Error())
		}
		for i := range q.Items {
			q.Items[i].PRs, q.Items[i].PRsLoaded = prsFor(all, q.Items[i].Key), true
		}
	})
}

func (a *App) updateQueue(gen int, fn func(*TesterQueue)) {
	a.mu.Lock()
	if gen != a.queueGen || a.queue == nil {
		a.mu.Unlock()
		return
	}
	q := cloneQueue(*a.queue)
	fn(&q)
	a.queue = &q
	out := cloneQueue(q)
	a.mu.Unlock()
	a.emit("tester-queue", out)
}

// JiraStatuses lists the statuses on the Jira site, for choosing which to test.
func (a *App) JiraStatuses() ([]string, error) {
	site := a.Settings().Jira.Site
	if site == "" {
		return []string{}, errors.New("add your Jira site first")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	return a.jiraClient().Statuses(ctx, site)
}
