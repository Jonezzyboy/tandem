package gh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jonezzyboy/tandem/internal/gitx"
)

func apiView(ctx context.Context, dir, selector string) (*PR, error) {
	var owner, name, number string
	if m := prURL.FindStringSubmatch(selector); m != nil {
		owner, name, number = m[1], m[2], m[3]
	} else {
		var err error
		if owner, name, err = repoOf(ctx, dir); err != nil {
			return nil, err
		}
		if _, err := strconv.Atoi(selector); err == nil {
			number = selector
		}
	}
	if number != "" {
		out, err := graphqlAPI(ctx, prFields+"\nquery($o: String!, $r: String!, $n: Int!) { repository(owner: $o, name: $r) { pullRequest(number: $n) { ...F } } }",
			map[string]any{"o": owner, "r": name, "n": atoi(number)})
		if err != nil {
			return nil, err
		}
		var body struct {
			Data struct {
				Repository struct {
					PullRequest *gqlPR `json:"pullRequest"`
				} `json:"repository"`
			} `json:"data"`
		}
		if err := unmarshal(out, &body); err != nil {
			return nil, err
		}
		if body.Data.Repository.PullRequest == nil {
			return nil, nil
		}
		return allChecks(ctx, owner, name, body.Data.Repository.PullRequest)
	}
	// gh pr view <branch> shows the branch's open PR, else its newest.
	out, err := graphqlAPI(ctx, prFields+"\nquery($o: String!, $r: String!, $b: String!) { repository(owner: $o, name: $r) { pullRequests(headRefName: $b, first: 10, orderBy: {field: CREATED_AT, direction: DESC}) { nodes { ...F } } } }",
		map[string]any{"o": owner, "r": name, "b": selector})
	if err != nil {
		return nil, err
	}
	var body struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []*gqlPR `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := unmarshal(out, &body); err != nil {
		return nil, err
	}
	nodes := body.Data.Repository.PullRequests.Nodes
	if len(nodes) == 0 {
		return nil, nil
	}
	pick := nodes[0]
	for _, n := range nodes {
		if n.State == "OPEN" {
			pick = n
			break
		}
	}
	return allChecks(ctx, owner, name, pick)
}

const checksQuery = `query($o: String!, $r: String!, $oid: GitObjectID!, $after: String!) {
  repository(owner: $o, name: $r) { object(oid: $oid) { ... on Commit { statusCheckRollup { contexts(first: 100, after: $after) {` + checkPage + `} } } } }
}`

// allChecks is g with every page of its checks: a failure past the first page
// must still stop a merge, so a page that can't be read is an error.
func allChecks(ctx context.Context, owner, name string, g *gqlPR) (*PR, error) {
	pr, complete := g.pr()
	if complete {
		return pr, nil
	}
	page := g.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts.PageInfo
	for page.HasNextPage {
		out, err := graphqlAPI(ctx, checksQuery, map[string]any{"o": owner, "r": name, "oid": pr.HeadRefOid, "after": page.EndCursor})
		if err != nil {
			return nil, err
		}
		var body struct {
			Data struct {
				Repository struct {
					Object struct {
						StatusCheckRollup *struct {
							Contexts checkContexts `json:"contexts"`
						} `json:"statusCheckRollup"`
					} `json:"object"`
				} `json:"repository"`
			} `json:"data"`
		}
		if err := unmarshal(out, &body); err != nil {
			return nil, err
		}
		r := body.Data.Repository.Object.StatusCheckRollup
		if r == nil {
			return nil, fmt.Errorf("GitHub didn't return all the checks of #%d", pr.Number)
		}
		pr.StatusCheckRollup = append(pr.StatusCheckRollup, r.Contexts.Nodes...)
		page = r.Contexts.PageInfo
	}
	return pr, nil
}

// apiFailedLog lays the job's log out as gh run view --log-failed does: job,
// step and line, tab-separated.
// shortcut: every line is labelled with the first failed step, since the API
// doesn't map log lines to steps; split on ##[group] markers if that matters.
func apiFailedLog(ctx context.Context, dir, jobID string) (string, error) {
	repo, err := repoPath(ctx, dir)
	if err != nil {
		return "", err
	}
	var job struct {
		Name  string `json:"name"`
		Steps []struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
		} `json:"steps"`
	}
	if err := rest(ctx, http.MethodGet, repo+"/actions/jobs/"+jobID, nil, &job); err != nil {
		return "", err
	}
	step := "UNKNOWN STEP"
	for _, s := range job.Steps {
		if s.Conclusion == "failure" {
			step = s.Name
			break
		}
	}
	resp, err := request(ctx, http.MethodGet, repo+"/actions/jobs/"+jobID+"/logs", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode/100 != 2 {
		return "", &apiError{Status: resp.StatusCode, Message: errorMessage(data)}
	}
	var b strings.Builder
	for line := range strings.SplitSeq(strings.TrimRight(string(data), "\n"), "\n") {
		b.WriteString(job.Name + "\t" + step + "\t" + strings.TrimSuffix(line, "\r") + "\n")
	}
	return strings.TrimSpace(b.String()), nil
}

func apiRerunFailed(ctx context.Context, dir, runID string) error {
	repo, err := repoPath(ctx, dir)
	if err != nil {
		return err
	}
	return rest(ctx, http.MethodPost, repo+"/actions/runs/"+runID+"/rerun-failed-jobs", nil, nil)
}

func apiCreate(ctx context.Context, dir string, o CreateOpts) (int, string, error) {
	repo, err := repoPath(ctx, dir)
	if err != nil {
		return 0, "", err
	}
	var pr struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	err = rest(ctx, http.MethodPost, repo+"/pulls", map[string]any{
		"base": o.Base, "head": o.Head, "title": o.Title, "body": o.Body, "draft": o.Draft,
	}, &pr)
	if err != nil {
		return 0, "", err
	}
	if len(o.Reviewers) > 0 {
		users, teams := []string{}, []string{}
		for _, r := range o.Reviewers {
			if _, team, ok := strings.Cut(r, "/"); ok {
				teams = append(teams, team)
			} else {
				users = append(users, r)
			}
		}
		// The PR exists by now; a caller that retries finds it by its branch.
		if err := rest(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/%d/requested_reviewers", repo, pr.Number),
			map[string]any{"reviewers": users, "team_reviewers": teams}, nil); err != nil {
			return 0, "", fmt.Errorf("opened %s but requesting reviewers failed: %w", pr.HTMLURL, err)
		}
	}
	return pr.Number, pr.HTMLURL, nil
}

func apiMerge(ctx context.Context, dir string, number int, method, head string) error {
	repo, err := repoPath(ctx, dir)
	if err != nil {
		return err
	}
	err = rest(ctx, http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge", repo, number),
		map[string]any{"merge_method": method, "sha": head}, nil)
	var ae *apiError
	if !errors.As(err, &ae) || !strings.Contains(strings.ToLower(ae.Message), "merge queue") {
		return err
	}
	// gh pr merge adds the PR to the queue when the base branch has one.
	id, err := prNodeID(ctx, dir, number)
	if err != nil {
		return err
	}
	_, err = graphqlAPI(ctx, `mutation($id: ID!, $head: GitObjectID) { enqueuePullRequest(input: {pullRequestId: $id, expectedHeadOid: $head}) { clientMutationId } }`,
		map[string]any{"id": id, "head": head})
	return err
}

func apiEdit(ctx context.Context, dir string, number int, fields map[string]any) error {
	repo, err := repoPath(ctx, dir)
	if err != nil {
		return err
	}
	return rest(ctx, http.MethodPatch, fmt.Sprintf("%s/pulls/%d", repo, number), fields, nil)
}

func apiReady(ctx context.Context, dir string, number int) error {
	id, err := prNodeID(ctx, dir, number)
	if err != nil {
		return err
	}
	_, err = graphqlAPI(ctx, `mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { clientMutationId } }`,
		map[string]any{"id": id})
	return err
}

func prNodeID(ctx context.Context, dir string, number int) (string, error) {
	repo, err := repoPath(ctx, dir)
	if err != nil {
		return "", err
	}
	var pr struct {
		NodeID string `json:"node_id"`
	}
	if err := rest(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", repo, number), nil, &pr); err != nil {
		return "", err
	}
	return pr.NodeID, nil
}

// searchQuery turns gh search prs flags into a search query.
func searchQuery(qualifiers []string) (q, sort string) {
	terms := []string{"is:pr"}
	for _, f := range qualifiers {
		k, v, _ := strings.Cut(strings.TrimPrefix(f, "--"), "=")
		switch {
		case !strings.HasPrefix(f, "--"):
			terms = append(terms, f)
		case k == "merged":
			terms = append(terms, "is:merged")
		case k == "owner":
			terms = append(terms, "user:"+v)
		case k == "sort":
			sort = v
		default:
			terms = append(terms, k+":"+v)
		}
	}
	return strings.Join(terms, " "), sort
}

func apiSearch(ctx context.Context, qualifiers []string) ([]SearchPR, error) {
	q, sort := searchQuery(qualifiers)
	path := "/search/issues?per_page=" + strconv.Itoa(SearchLimit) + "&q=" + url.QueryEscape(q)
	if sort != "" {
		path += "&sort=" + url.QueryEscape(sort) + "&order=desc"
	}
	var body struct {
		Items []struct {
			Number        int       `json:"number"`
			Title         string    `json:"title"`
			HTMLURL       string    `json:"html_url"`
			Draft         bool      `json:"draft"`
			UpdatedAt     time.Time `json:"updated_at"`
			RepositoryURL string    `json:"repository_url"`
			User          struct {
				Login string `json:"login"`
			} `json:"user"`
		} `json:"items"`
	}
	if err := rest(ctx, http.MethodGet, path, nil, &body); err != nil {
		return nil, err
	}
	prs := make([]SearchPR, 0, len(body.Items))
	for _, it := range body.Items {
		p := SearchPR{Number: it.Number, Title: it.Title, URL: it.HTMLURL, IsDraft: it.Draft, UpdatedAt: it.UpdatedAt}
		p.Repository.NameWithOwner = strings.TrimPrefix(it.RepositoryURL, apiBase+"/repos/")
		p.Author.Login = it.User.Login
		prs = append(prs, p)
	}
	return prs, nil
}

// apiClone clones over HTTPS; the app's git config supplies the token.
func apiClone(ctx context.Context, repo, dir string) error {
	_, err := gitx.Run(ctx, "", "clone", "--quiet", "https://github.com/"+repo+".git", dir)
	return err
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

type ghStack struct {
	Number       int `json:"number"`
	PullRequests []struct {
		Number int `json:"number"`
	} `json:"pull_requests"`
}

func (s *ghStack) top() int {
	return s.PullRequests[len(s.PullRequests)-1].Number
}

func stackOf(ctx context.Context, repo string, pr int) (*ghStack, error) {
	var stacks []ghStack
	err := rest(ctx, http.MethodGet, fmt.Sprintf("%s/stacks?pull_request=%d", repo, pr), nil, &stacks)
	if ae := (*apiError)(nil); errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return nil, fmt.Errorf("stacked PRs aren't enabled for %s on GitHub", strings.TrimPrefix(repo, "/repos/"))
	}
	if err != nil || len(stacks) == 0 || len(stacks[0].PullRequests) == 0 {
		return nil, err
	}
	return &stacks[0], nil
}

// apiLinkStack does what gh stack link does through GitHub's Stacks API, which
// can only append to a stack's top.
func apiLinkStack(ctx context.Context, dir string, below, above int) error {
	repo, err := repoPath(ctx, dir)
	if err != nil {
		return err
	}
	lower, err := stackOf(ctx, repo, below)
	if err != nil {
		return err
	}
	upper, err := stackOf(ctx, repo, above)
	if err != nil {
		return err
	}
	switch {
	case upper != nil && lower != nil && upper.Number == lower.Number:
		return nil
	case upper != nil:
		return fmt.Errorf("#%d is already in GitHub stack %d: unstack it on github.com to link it to #%d", above, upper.Number, below)
	case lower == nil:
		return rest(ctx, http.MethodPost, repo+"/stacks", map[string]any{"pull_requests": []int{below, above}}, nil)
	case lower.top() == below:
		return rest(ctx, http.MethodPost, fmt.Sprintf("%s/stacks/%d/add", repo, lower.Number), map[string]any{"pull_requests": []int{above}}, nil)
	default:
		return fmt.Errorf("#%d already has #%d on top in GitHub stack %d, and a GitHub stack can't branch", below, lower.top(), lower.Number)
	}
}
