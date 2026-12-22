package gh

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// prFields matches viewFields, with the check rollup gh pr view flattens.
const prFields = `fragment F on PullRequest {
  number url state title body isDraft reviewDecision headRefOid baseRefName mergeCommit { oid }
  commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 100) {` + checkPage + `} } } } }
}`

const checkPage = `
    pageInfo { hasNextPage endCursor }
    nodes { ... on CheckRun { name status conclusion detailsUrl } ... on StatusContext { context state } }
  `

// checkContexts is one checkPage.
type checkContexts struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []Check `json:"nodes"`
}

// prefetchBatch keeps a query's aliases well under GitHub's node limits.
const prefetchBatch = 50

var prURL = regexp.MustCompile(`^https://github\.com/([\w.-]+)/([\w.-]+)/pull/(\d+)$`)

type prefetched struct {
	at  time.Time
	prs map[string]*PR
}

type prefetchKey struct{}

// Prefetch reads the PRs at urls with one GraphQL query per batch and returns
// ctx carrying them for Cached. A PR it can't read is left out, so the caller
// falls back to View for it.
func Prefetch(ctx context.Context, urls []string) context.Context {
	p := prefetched{at: time.Now(), prs: map[string]*PR{}}
	var batch []string
	var q strings.Builder
	flush := func() {
		if len(batch) > 0 {
			fetchBatch(ctx, prFields+"\nquery {"+q.String()+"}", batch, p.prs)
		}
		batch, q = nil, strings.Builder{}
	}
	seen := map[string]bool{}
	for _, u := range urls {
		m := prURL.FindStringSubmatch(u)
		if m == nil || seen[u] {
			continue
		}
		seen[u] = true
		fmt.Fprintf(&q, " p%d: repository(owner: %q, name: %q) { pullRequest(number: %s) { ...F } }", len(batch), m[1], m[2], m[3])
		if batch = append(batch, u); len(batch) == prefetchBatch {
			flush()
		}
	}
	flush()
	return context.WithValue(ctx, prefetchKey{}, p)
}

func fetchBatch(ctx context.Context, query string, urls []string, into map[string]*PR) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// A PR GitHub can't resolve fails the query but leaves the others in the output.
	if usingAPI() {
		out, _ := graphqlAPI(ctx, query, nil)
		decodeBatch([]byte(out), urls, into)
		return
	}
	if apiOnly.Load() {
		return
	}
	out, _ := exec.CommandContext(ctx, "gh", "api", "graphql", "-f", "query="+query).Output()
	decodeBatch(out, urls, into)
}

// gqlPR is prFields as GraphQL returns it.
type gqlPR struct {
	PR
	Commits struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct {
					Contexts checkContexts `json:"contexts"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

// pr flattens the check rollup as gh pr view does; complete is false when the
// PR has more checks than one page holds.
func (g *gqlPR) pr() (pr *PR, complete bool) {
	p := g.PR
	if n := g.Commits.Nodes; len(n) > 0 && n[0].Commit.StatusCheckRollup != nil {
		c := n[0].Commit.StatusCheckRollup.Contexts
		p.StatusCheckRollup = c.Nodes
		complete = !c.PageInfo.HasNextPage
	} else {
		complete = true
	}
	return &p, complete
}

func decodeBatch(out []byte, urls []string, into map[string]*PR) {
	var resp struct {
		Data map[string]*struct {
			PullRequest *gqlPR `json:"pullRequest"`
		} `json:"data"`
	}
	if json.Unmarshal(out, &resp) != nil {
		return
	}
	for i, u := range urls {
		r := resp.Data["p"+strconv.Itoa(i)]
		if r == nil || r.PullRequest == nil {
			continue
		}
		if pr, complete := r.PullRequest.pr(); complete {
			into[u] = pr
		}
	}
}

// Cached is the PR at url as Prefetch read it into ctx.
func Cached(ctx context.Context, url string) (*PR, bool) {
	p, _ := ctx.Value(prefetchKey{}).(prefetched)
	pr, ok := p.prs[url]
	return pr, ok
}

// PrefetchedAt is when the PRs ctx carries were read, ok false when it has none.
func PrefetchedAt(ctx context.Context) (time.Time, bool) {
	p, ok := ctx.Value(prefetchKey{}).(prefetched)
	return p.at, ok
}
