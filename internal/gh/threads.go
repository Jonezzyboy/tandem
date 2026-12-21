package gh

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

type Thread struct {
	ID         string    `json:"id"`
	Path       string    `json:"path"`
	Line       int       `json:"line"`
	Outdated   bool      `json:"outdated"`
	Resolved   bool      `json:"resolved"`
	CanReply   bool      `json:"canReply"`
	CanResolve bool      `json:"canResolve"`
	Comments   []Comment `json:"comments"`
}

type Comment struct {
	Author   string    `json:"author"`
	Body     string    `json:"body"`
	URL      string    `json:"url"`
	At       time.Time `json:"at"`
	DiffHunk string    `json:"diffHunk"`
}

const threadsQuery = `query($owner: String!, $repo: String!, $n: Int!) {
  repository(owner: $owner, name: $repo) { pullRequest(number: $n) { reviewThreads(first: 100) { nodes {
    id isResolved isOutdated path line originalLine viewerCanReply viewerCanResolve
    comments(first: 50) { nodes { author { login } body url createdAt diffHunk } }
  } } } }
}`

// Threads lists a PR's review threads in the order GitHub gives them.
// shortcut: first 100 threads and 50 comments each, page if a PR ever has more.
func Threads(ctx context.Context, dir string, number int) ([]Thread, error) {
	if d := demo.Load(); d != nil {
		return d.threads(ctx, dir, number)
	}
	var out string
	var err error
	if usingAPI() {
		owner, repo, rerr := repoOf(ctx, dir)
		if rerr != nil {
			return nil, rerr
		}
		out, err = graphqlAPI(ctx, threadsQuery, map[string]any{"owner": owner, "repo": repo, "n": number})
	} else {
		out, err = run(ctx, dir, "", "api", "graphql", "-f", "query="+threadsQuery,
			"-F", "owner={owner}", "-F", "repo={repo}", "-F", "n="+strconv.Itoa(number))
	}
	if err != nil {
		return nil, err
	}
	var body struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							ID               string `json:"id"`
							IsResolved       bool   `json:"isResolved"`
							IsOutdated       bool   `json:"isOutdated"`
							Path             string `json:"path"`
							Line             int    `json:"line"`
							OriginalLine     int    `json:"originalLine"`
							ViewerCanReply   bool   `json:"viewerCanReply"`
							ViewerCanResolve bool   `json:"viewerCanResolve"`
							Comments         struct {
								Nodes []struct {
									Author *struct {
										Login string `json:"login"`
									} `json:"author"`
									Body      string    `json:"body"`
									URL       string    `json:"url"`
									CreatedAt time.Time `json:"createdAt"`
									DiffHunk  string    `json:"diffHunk"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &body); err != nil {
		return nil, fmt.Errorf("parse review threads: %w", err)
	}
	var threads []Thread
	for _, n := range body.Data.Repository.PullRequest.ReviewThreads.Nodes {
		t := Thread{ID: n.ID, Path: n.Path, Line: n.Line, Outdated: n.IsOutdated, Resolved: n.IsResolved,
			CanReply: n.ViewerCanReply, CanResolve: n.ViewerCanResolve, Comments: []Comment{}}
		if t.Line == 0 {
			t.Line = n.OriginalLine
		}
		for _, c := range n.Comments.Nodes {
			author := "ghost"
			if c.Author != nil {
				author = c.Author.Login
			}
			t.Comments = append(t.Comments, Comment{Author: author, Body: c.Body, URL: c.URL, At: c.CreatedAt, DiffHunk: c.DiffHunk})
		}
		threads = append(threads, t)
	}
	return threads, nil
}

// ReplyThread adds a comment to a review thread.
func ReplyThread(ctx context.Context, dir, threadID, body string) error {
	if d := demo.Load(); d != nil {
		return d.reply(threadID, body)
	}
	const q = "mutation($id: ID!, $body: String!) { addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: $id, body: $body}) { comment { id } } }"
	if usingAPI() {
		_, err := graphqlAPI(ctx, q, map[string]any{"id": threadID, "body": body})
		return err
	}
	_, err := run(ctx, dir, "", "api", "graphql", "-f", "query="+q, "-f", "id="+threadID, "-f", "body="+body)
	return err
}

// ResolveThread resolves a review thread with reason ADDRESSED, WONT_FIX or
// INVALID.
func ResolveThread(ctx context.Context, dir, threadID, reason string) error {
	if d := demo.Load(); d != nil {
		return d.resolve(threadID)
	}
	const q = "mutation($id: ID!, $reason: PullRequestReviewThreadResolutionReason) { resolveReviewThread(input: {threadId: $id, resolutionReason: $reason}) { thread { isResolved } } }"
	if usingAPI() {
		_, err := graphqlAPI(ctx, q, map[string]any{"id": threadID, "reason": reason})
		return err
	}
	_, err := run(ctx, dir, "", "api", "graphql", "-f", "query="+q, "-f", "id="+threadID, "-f", "reason="+reason)
	return err
}
