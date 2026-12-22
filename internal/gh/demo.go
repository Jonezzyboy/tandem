package gh

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

// The demo answers every call from pull requests kept in memory and in
// github.json beside the sample repos' bare remotes, so the app can be tried
// without a GitHub account. CI and reviews move on with time: checks run for
// demoCI after each push and a ready PR is approved demoReview later.

const (
	demoCI     = 12 * time.Second
	demoReview = 25 * time.Second
)

// DemoSeed is a pull request the demo starts with. A Repo without a bare
// remote only shows up in searches, such as a review request from a colleague.
type DemoSeed struct {
	Repo, Branch, Title, Body, Author string
	Age                               time.Duration
	Draft, FailingTest                bool
	ReviewRequested                   bool
	Threads                           []Thread
}

type demoPR struct {
	Repo     string    `json:"repo"`
	Number   int       `json:"number"`
	Branch   string    `json:"branch"`
	Base     string    `json:"base"`
	Title    string    `json:"title"`
	Body     string    `json:"body"`
	Author   string    `json:"author"`
	State    string    `json:"state"`
	Draft    bool      `json:"draft"`
	Created  time.Time `json:"created"`
	ReadyAt  time.Time `json:"readyAt"`
	Head     string    `json:"head"`
	PushedAt time.Time `json:"pushedAt"`
	Failing  bool      `json:"failing"`
	Runs     int       `json:"runs"`
	Merge    string    `json:"merge,omitempty"`
	Review   bool      `json:"review,omitempty"`
	Threads  []Thread  `json:"threads,omitempty"`
}

type demoStore struct {
	remotes string
	user    User
	mu      sync.Mutex
	prs     []*demoPR
}

var demo atomic.Pointer[demoStore]

// UseDemo answers GitHub calls from the demo whose bare remotes live under
// remotes, signed in as user; "" turns the demo off.
func UseDemo(remotes string, user User) error {
	if remotes == "" {
		demo.Store(nil)
		return nil
	}
	d := &demoStore{remotes: remotes, user: user}
	data, err := os.ReadFile(d.file())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &d.prs); err != nil {
			return fmt.Errorf("read demo pull requests: %w", err)
		}
	}
	demo.Store(d)
	return nil
}

// SeedDemo writes the pull requests a new demo under remotes starts with, each
// as if opened its Age ago. They're saved together, so a demo cut off while
// being built isn't taken for a finished one.
func SeedDemo(ctx context.Context, remotes string, user User, seeds []DemoSeed) error {
	d := &demoStore{remotes: remotes, user: user}
	for _, s := range seeds {
		at := time.Now().Add(-s.Age)
		pr := &demoPR{Repo: s.Repo, Number: d.next(), Branch: s.Branch, Base: "main", Title: s.Title, Body: s.Body,
			Author: cmp.Or(s.Author, d.user.Login), State: "OPEN", Draft: s.Draft, Created: at, ReadyAt: at, PushedAt: at,
			Failing: s.FailingTest, Review: s.ReviewRequested, Threads: s.Threads}
		if d.hasRemote(s.Repo) {
			head, err := d.headOf(ctx, s.Repo, s.Branch)
			if err != nil {
				return err
			}
			pr.Head = head
		}
		d.prs = append(d.prs, pr)
	}
	return d.save()
}

func (d *demoStore) file() string { return filepath.Join(d.remotes, "github.json") }

func (d *demoStore) save() error {
	data, err := json.MarshalIndent(d.prs, "", "  ")
	if err != nil {
		return err
	}
	return change.WriteFile(d.file(), data)
}

func (d *demoStore) bare(repo string) string { return filepath.Join(d.remotes, repo+".git") }

func (d *demoStore) hasRemote(repo string) bool {
	_, err := os.Stat(d.bare(repo))
	return err == nil
}

// next numbers PRs across every repo, so the sample change's PRs differ.
func (d *demoStore) next() int {
	n := 40
	for _, p := range d.prs {
		n = max(n, p.Number)
	}
	return n + 1
}

func (d *demoStore) headOf(ctx context.Context, repo, branch string) (string, error) {
	out, err := gitx.Run(ctx, d.bare(repo), "rev-parse", "--verify", "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("%s has no branch %s on GitHub: push it first", repo, branch)
	}
	return strings.TrimSpace(out), nil
}

// repoOf is owner/name from dir's origin, the bare remote <remotes>/<owner>/<name>.git.
func (d *demoStore) repoOf(ctx context.Context, dir string) (string, error) {
	u, err := gitx.Run(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", err
	}
	u = strings.TrimSuffix(strings.TrimSpace(u), ".git")
	return filepath.Base(filepath.Dir(u)) + "/" + filepath.Base(u), nil
}

func (d *demoStore) find(repo string, number int) (*demoPR, error) {
	for _, p := range d.prs {
		if p.Repo == repo && p.Number == number {
			return p, nil
		}
	}
	return nil, fmt.Errorf("%s has no pull request #%d", repo, number)
}

func (d *demoStore) inDir(ctx context.Context, dir string, number int) (*demoPR, error) {
	repo, err := d.repoOf(ctx, dir)
	if err != nil {
		return nil, err
	}
	return d.find(repo, number)
}

func (p *demoPR) url() string { return fmt.Sprintf("https://github.com/%s/pull/%d", p.Repo, p.Number) }

// refresh notices a push since the last look, which restarts CI.
func (d *demoStore) refresh(ctx context.Context, p *demoPR) {
	if p.State != "OPEN" || !d.hasRemote(p.Repo) {
		return
	}
	if head, err := d.headOf(ctx, p.Repo, p.Branch); err == nil && head != p.Head {
		p.Head, p.PushedAt = head, time.Now()
		_ = d.save()
	}
}

func (d *demoStore) view(p *demoPR) *PR {
	pr := &PR{Number: p.Number, URL: p.url(), State: p.State, Title: p.Title, Body: p.Body, IsDraft: p.Draft,
		HeadRefOid: p.Head, BaseRefName: p.Base, ReviewDecision: "REVIEW_REQUIRED"}
	if !p.Draft && time.Since(p.ReadyAt) > demoReview {
		pr.ReviewDecision = "APPROVED"
	}
	if p.Merge != "" {
		pr.MergeCommit = &struct {
			OID string `json:"oid"`
		}{p.Merge}
	}
	job := fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", p.Repo, p.Number*100+p.Runs, p.Number*100+p.Runs+1)
	done := time.Since(p.PushedAt) > demoCI
	for _, name := range []string{"build", "test"} {
		c := Check{Name: name, Status: "IN_PROGRESS", DetailsURL: job}
		if done {
			c.Status, c.Conclusion = "COMPLETED", "SUCCESS"
			if name == "test" && p.Failing {
				c.Conclusion = "FAILURE"
			}
		}
		pr.StatusCheckRollup = append(pr.StatusCheckRollup, c)
	}
	return pr
}

func (d *demoStore) viewPR(ctx context.Context, dir, selector string) (*PR, error) {
	repo, err := d.repoOf(ctx, dir)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if m := prURL.FindStringSubmatch(selector); m != nil {
		repo, selector = m[1]+"/"+m[2], m[3]
	}
	var found *demoPR
	if n, err := strconv.Atoi(selector); err == nil {
		if found, err = d.find(repo, n); err != nil {
			return nil, err
		}
	} else {
		for _, p := range d.prs {
			// Like GitHub, an open PR for the branch wins over a closed one.
			if p.Repo == repo && p.Branch == selector && (found == nil || p.State == "OPEN") {
				found = p
			}
		}
	}
	if found == nil {
		return nil, nil
	}
	d.refresh(ctx, found)
	return d.view(found), nil
}

func (d *demoStore) create(ctx context.Context, dir string, o CreateOpts) (int, string, error) {
	repo, err := d.repoOf(ctx, dir)
	if err != nil {
		return 0, "", err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	head, err := d.headOf(ctx, repo, o.Head)
	if err != nil {
		return 0, "", err
	}
	for _, p := range d.prs {
		if p.Repo == repo && p.Branch == o.Head && p.State == "OPEN" {
			return 0, "", fmt.Errorf("a pull request for branch %q already exists: %s", o.Head, p.url())
		}
	}
	now := time.Now()
	p := &demoPR{Repo: repo, Number: d.next(), Branch: o.Head, Base: o.Base, Title: o.Title, Body: o.Body,
		Author: d.user.Login, State: "OPEN", Draft: o.Draft, Created: now, ReadyAt: now, Head: head, PushedAt: now}
	d.prs = append(d.prs, p)
	return p.Number, p.url(), d.save()
}

// merge lands the PR on its base in the bare remote, as one commit for squash
// and rebase or a merge commit for merge.
// shortcut: rebase squashes too, replay each commit if the demo ever shows history.
func (d *demoStore) merge(ctx context.Context, dir string, number int, method, head string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, err := d.inDir(ctx, dir, number)
	if err != nil {
		return err
	}
	if p.State != "OPEN" {
		return fmt.Errorf("pull request #%d is %s", number, strings.ToLower(p.State))
	}
	d.refresh(ctx, p)
	if head != "" && head != p.Head {
		return errors.New("head branch was modified: review and try the merge again")
	}
	if p.Draft {
		return errors.New("pull request is still a draft")
	}
	bare := d.bare(p.Repo)
	base, err := gitx.Run(ctx, bare, "rev-parse", "refs/heads/"+p.Base)
	if err != nil {
		return err
	}
	base = strings.TrimSpace(base)
	tree, err := gitx.Run(ctx, bare, "merge-tree", "--write-tree", base, p.Head)
	if err != nil {
		return errors.New("pull request has merge conflicts")
	}
	args := []string{"-c", "user.name=GitHub", "-c", "user.email=noreply@github.com", "commit-tree",
		strings.SplitN(strings.TrimSpace(tree), "\n", 2)[0], "-p", base}
	if method == "merge" {
		args = append(args, "-p", p.Head, "-m", fmt.Sprintf("Merge pull request #%d from %s", p.Number, p.Branch))
	} else {
		args = append(args, "-m", fmt.Sprintf("%s (#%d)", p.Title, p.Number))
	}
	commit, err := gitx.Run(ctx, bare, args...)
	if err != nil {
		return err
	}
	commit = strings.TrimSpace(commit)
	if _, err := gitx.Run(ctx, bare, "update-ref", "refs/heads/"+p.Base, commit, base); err != nil {
		return err
	}
	p.State, p.Merge = "MERGED", commit
	return d.save()
}

func (d *demoStore) edit(ctx context.Context, dir string, number int, fn func(*demoPR)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, err := d.inDir(ctx, dir, number)
	if err != nil {
		return err
	}
	fn(p)
	return d.save()
}

func (d *demoStore) rerunFailed(ctx context.Context, dir, runID string) error {
	repo, err := d.repoOf(ctx, dir)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.prs {
		if p.Repo == repo && strconv.Itoa(p.Number*100+p.Runs) == runID {
			p.Failing, p.Runs, p.PushedAt = false, p.Runs+1, time.Now()
			return d.save()
		}
	}
	return fmt.Errorf("no workflow run %s in %s", runID, repo)
}

const demoFailedLog = "test\tRun npm test\tFAIL src/theme.test.js\n" +
	"test\tRun npm test\t  ● dark theme › uses the dark palette for buttons\n" +
	"test\tRun npm test\t    expect(received).toBe(expected)\n" +
	"test\tRun npm test\t    Expected: \"#16171c\"\n" +
	"test\tRun npm test\t    Received: \"#ffffff\"\n" +
	"test\tRun npm test\tTests: 1 failed, 11 passed, 12 total"

func (d *demoStore) search(qualifiers []string) []SearchPR {
	review := slices.Contains(qualifiers, "--review-requested=@me")
	mine := slices.Contains(qualifiers, "--author=@me")
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []SearchPR
	for _, p := range d.prs {
		if p.State != "OPEN" || !(review && p.Review || mine && p.Author == d.user.Login) {
			continue
		}
		s := SearchPR{Number: p.Number, Title: p.Title, URL: p.url(), IsDraft: p.Draft, UpdatedAt: p.PushedAt}
		s.Repository.NameWithOwner, s.Author.Login = p.Repo, p.Author
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b SearchPR) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return out
}

func (d *demoStore) openPRs(ctx context.Context, owner string) []OpenPR {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []OpenPR
	for _, p := range d.prs {
		if p.State != "OPEN" || !strings.HasPrefix(p.Repo, owner+"/") {
			continue
		}
		d.refresh(ctx, p)
		ci := "SUCCESS"
		switch {
		case time.Since(p.PushedAt) <= demoCI:
			ci = "PENDING"
		case p.Failing:
			ci = "FAILURE"
		}
		out = append(out, OpenPR{Repo: p.Repo, Number: p.Number, URL: p.url(), Title: p.Title, Draft: p.Draft,
			Author: p.Author, Updated: p.PushedAt, Branch: p.Branch, CI: ci})
	}
	return out
}

func (d *demoStore) threads(ctx context.Context, dir string, number int) ([]Thread, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, err := d.inDir(ctx, dir, number)
	if err != nil {
		return nil, err
	}
	return slices.Clone(p.Threads), nil
}

func (d *demoStore) thread(id string, fn func(*Thread)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.prs {
		for i := range p.Threads {
			if p.Threads[i].ID == id {
				fn(&p.Threads[i])
				return d.save()
			}
		}
	}
	return fmt.Errorf("no review thread %s", id)
}

func (d *demoStore) reply(threadID, body string) error {
	return d.thread(threadID, func(t *Thread) {
		t.Comments = append(t.Comments, Comment{Author: d.user.Login, Body: body, At: time.Now()})
	})
}

func (d *demoStore) resolve(threadID string) error {
	return d.thread(threadID, func(t *Thread) { t.Resolved = true })
}

var demoReviewers = []Reviewer{
	{Login: "maya-chen", Name: "Maya Chen", Recent: 4},
	{Login: "jordan-lee", Name: "Jordan Lee", Recent: 2},
	{Login: "acme/frontend", Name: "Frontend", Team: true},
	{Login: "priya-nair", Name: "Priya Nair"},
}
