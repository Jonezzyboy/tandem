package gh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jonezzyboy/tandem/internal/gitx"
)

// The sandboxed app can't run the gh CLI, so once UseToken is given a token
// every call goes to the GitHub API with it instead.

var (
	token      atomic.Pointer[string]
	apiBase    = "https://api.github.com"
	httpClient = &http.Client{Timeout: 60 * time.Second}
)

// UseToken switches the package to the GitHub API, signed in with t; "" goes
// back to the gh CLI.
func UseToken(t string) {
	token.Store(&t)
}

// apiOnly is set where the gh CLI can't run, so a missing token means signed out.
var apiOnly atomic.Bool

var errSignedOut = errors.New("not signed in to GitHub")

// RequireToken stops calls without a token falling back to the gh CLI.
func RequireToken() {
	apiOnly.Store(true)
}

func usingAPI() bool {
	t := token.Load()
	return t != nil && *t != ""
}

// apiError is a GitHub API response outside 2xx.
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("GitHub API %d: %s", e.Status, e.Message)
}

func request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+*token.Load())
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Tandem")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return httpClient.Do(req)
}

// rest sends body as JSON and decodes the reply into out, when out is not nil.
func rest(ctx context.Context, method, path string, body, out any) error {
	resp, err := request(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return &apiError{Status: resp.StatusCode, Message: errorMessage(data)}
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func errorMessage(data []byte) string {
	var e struct {
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(data, &e) != nil {
		return strings.TrimSpace(string(data))
	}
	msgs := []string{}
	if e.Message != "" {
		msgs = append(msgs, e.Message)
	}
	for _, x := range e.Errors {
		if x.Message != "" {
			msgs = append(msgs, x.Message)
		}
	}
	return strings.Join(msgs, ": ")
}

// graphqlAPI returns the whole response, as gh api graphql prints it. Like gh,
// it reports GraphQL errors while still returning whatever data came back.
func graphqlAPI(ctx context.Context, query string, vars map[string]any) (string, error) {
	resp, err := request(ctx, http.MethodPost, "/graphql", map[string]any{"query": query, "variables": vars})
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
	var e struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(data, &e) == nil && len(e.Errors) > 0 {
		msgs := make([]string, len(e.Errors))
		for i, x := range e.Errors {
			msgs[i] = x.Message
		}
		return string(data), errors.New("GraphQL: " + strings.Join(msgs, ", "))
	}
	return string(data), nil
}

var remoteRepo = regexp.MustCompile(`github\.com[:/]([\w.-]+)/([\w.-]+?)(?:\.git)?/?$`)

// repoOf is the GitHub repo dir's origin points at.
func repoOf(ctx context.Context, dir string) (owner, name string, err error) {
	u, err := gitx.Run(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", "", err
	}
	m := remoteRepo.FindStringSubmatch(strings.TrimSpace(u))
	if m == nil {
		return "", "", fmt.Errorf("origin %s is not a GitHub repo", u)
	}
	return m[1], m[2], nil
}

// repoPath is /repos/<owner>/<name> for dir's origin.
func repoPath(ctx context.Context, dir string) (string, error) {
	owner, name, err := repoOf(ctx, dir)
	if err != nil {
		return "", err
	}
	return "/repos/" + owner + "/" + name, nil
}

func unmarshal(out string, v any) error {
	if err := json.Unmarshal([]byte(out), v); err != nil {
		return fmt.Errorf("parse GitHub reply: %w", err)
	}
	return nil
}

// graphql runs a query that takes no variables, through gh or the API.
func graphql(ctx context.Context, query string) (string, error) {
	if usingAPI() {
		return graphqlAPI(ctx, query, nil)
	}
	return run(ctx, "", "", "api", "graphql", "-f", "query="+query)
}

// Signed reports whether UseToken holds a token or the demo is on.
func Signed() bool {
	return usingAPI() || demo.Load() != nil
}
