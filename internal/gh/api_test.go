package gh

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

// fakeAPI answers GitHub API requests from routes keyed "METHOD /path", with
// GraphQL keyed by a word its query contains, and records every request.
type fakeAPI struct {
	t      *testing.T
	mu     sync.Mutex
	rest   map[string]string
	gql    map[string]string
	status map[string]int
	seen   []apiCall
}

type apiCall struct {
	Key  string
	Auth string
	Body map[string]any
}

func newFakeAPI(t *testing.T) (*fakeAPI, string) {
	f := &fakeAPI{t: t, rest: map[string]string{}, gql: map[string]string{}, status: map[string]int{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	oldBase := apiBase
	apiBase = srv.URL
	UseToken("tok")
	t.Cleanup(func() { apiBase = oldBase; UseToken("") })

	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "git@github.com:acme/widgets.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return f, dir
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	json.Unmarshal(data, &body)
	key := r.Method + " " + r.URL.Path
	reply, ok := f.rest[key]
	if q := key + "?" + r.URL.RawQuery; r.URL.RawQuery != "" && f.rest[q] != "" {
		key, reply, ok = q, f.rest[q], true
	}
	if r.URL.Path == "/graphql" {
		q, _ := body["query"].(string)
		for word, out := range f.gql {
			if strings.Contains(q, word) {
				key, reply, ok = "graphql "+word, out, true
				break
			}
		}
	}
	f.mu.Lock()
	f.seen = append(f.seen, apiCall{Key: key, Auth: r.Header.Get("Authorization"), Body: body})
	f.mu.Unlock()
	if !ok {
		f.t.Errorf("unexpected request %s %s", key, data)
		http.NotFound(w, r)
		return
	}
	if s := f.status[key]; s != 0 {
		w.WriteHeader(s)
	}
	io.WriteString(w, reply)
}

func (f *fakeAPI) call(key string) *apiCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.seen {
		if f.seen[i].Key == key {
			return &f.seen[i]
		}
	}
	f.t.Fatalf("no %s request; saw %+v", key, f.seen)
	return nil
}

const prJSON = `{"number": %d, "url": "u", "state": %q, "headRefOid": "abc", "baseRefName": "main",
  "commits": {"nodes": [{"commit": {"statusCheckRollup": {"contexts": {"pageInfo": {"hasNextPage": false},
  "nodes": [{"name": "ci", "status": "COMPLETED", "conclusion": "FAILURE"}]}}}}]}}`

func TestAPIViewBranchPrefersOpenPR(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.gql["pullRequests("] = `{"data": {"repository": {"pullRequests": {"nodes": [` +
		jsonf(prJSON, 2, "CLOSED") + `,` + jsonf(prJSON, 1, "OPEN") + `]}}}}`
	pr, err := View(context.Background(), dir, "DEV-1")
	if err != nil {
		t.Fatal(err)
	}
	if pr.Number != 1 || pr.Rollup().Fail != 1 {
		t.Fatalf("View = %+v", pr)
	}
	c := f.call("graphql pullRequests(")
	if c.Auth != "Bearer tok" {
		t.Errorf("Authorization %q", c.Auth)
	}
	if v := c.Body["variables"].(map[string]any); v["o"] != "acme" || v["r"] != "widgets" || v["b"] != "DEV-1" {
		t.Errorf("variables %v", v)
	}
}

func TestAPIViewBranchWithoutPR(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.gql["pullRequests("] = `{"data": {"repository": {"pullRequests": {"nodes": []}}}}`
	if pr, err := View(context.Background(), dir, "DEV-1"); pr != nil || err != nil {
		t.Fatalf("View = %+v, %v", pr, err)
	}
}

func TestAPIViewByURL(t *testing.T) {
	f, _ := newFakeAPI(t)
	f.gql["pullRequest(number"] = `{"data": {"repository": {"pullRequest": ` + jsonf(prJSON, 7, "MERGED") + `}}}`
	pr, err := View(context.Background(), "", "https://github.com/other/thing/pull/7")
	if err != nil || pr.Number != 7 || pr.State != "MERGED" {
		t.Fatalf("View = %+v, %v", pr, err)
	}
	if v := f.call("graphql pullRequest(number").Body["variables"].(map[string]any); v["o"] != "other" || v["n"] != 7.0 {
		t.Errorf("variables %v", v)
	}
}

func TestAPICreateRequestsUsersAndTeams(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.rest["POST /repos/acme/widgets/pulls"] = `{"number": 12, "html_url": "https://github.com/acme/widgets/pull/12"}`
	f.rest["POST /repos/acme/widgets/pulls/12/requested_reviewers"] = `{}`
	n, u, err := Create(context.Background(), dir, CreateOpts{Base: "main", Head: "DEV-1", Title: "T", Draft: true, Reviewers: []string{"sam", "acme/core"}})
	if err != nil || n != 12 || u != "https://github.com/acme/widgets/pull/12" {
		t.Fatalf("Create = %d %s %v", n, u, err)
	}
	if b := f.call("POST /repos/acme/widgets/pulls").Body; b["head"] != "DEV-1" || b["draft"] != true {
		t.Errorf("create body %v", b)
	}
	b := f.call("POST /repos/acme/widgets/pulls/12/requested_reviewers").Body
	if users, teams := b["reviewers"].([]any), b["team_reviewers"].([]any); len(users) != 1 || users[0] != "sam" || len(teams) != 1 || teams[0] != "core" {
		t.Errorf("reviewers body %v", b)
	}
}

func TestAPIMergeQueuesWhenTheBranchHasAQueue(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.rest["PUT /repos/acme/widgets/pulls/3/merge"] = `{"message": "Changes must be made through the merge queue"}`
	f.status["PUT /repos/acme/widgets/pulls/3/merge"] = http.StatusMethodNotAllowed
	f.rest["GET /repos/acme/widgets/pulls/3"] = `{"node_id": "PR_3"}`
	f.gql["enqueuePullRequest"] = `{"data": {}}`
	if err := Merge(context.Background(), dir, 3, "squash", "abc"); err != nil {
		t.Fatal(err)
	}
	if b := f.call("PUT /repos/acme/widgets/pulls/3/merge").Body; b["merge_method"] != "squash" || b["sha"] != "abc" {
		t.Errorf("merge body %v", b)
	}
	if v := f.call("graphql enqueuePullRequest").Body["variables"].(map[string]any); v["id"] != "PR_3" || v["head"] != "abc" {
		t.Errorf("enqueue variables %v", v)
	}
}

func TestAPIMergeReportsOtherRefusals(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.rest["PUT /repos/acme/widgets/pulls/3/merge"] = `{"message": "Head branch was modified"}`
	f.status["PUT /repos/acme/widgets/pulls/3/merge"] = http.StatusConflict
	err := Merge(context.Background(), dir, 3, "squash", "abc")
	if err == nil || !strings.Contains(err.Error(), "Head branch was modified") {
		t.Fatalf("Merge err = %v", err)
	}
}

func TestSearchQueryFromFlags(t *testing.T) {
	q, sort := searchQuery([]string{"DEV-1", "--merged", "--sort=updated", "--owner=acme", "--review-requested=@me", "--state=open"})
	if q != "is:pr DEV-1 is:merged user:acme review-requested:@me state:open" || sort != "updated" {
		t.Fatalf("searchQuery = %q, %q", q, sort)
	}
}

func TestAPISearch(t *testing.T) {
	f, _ := newFakeAPI(t)
	f.rest["GET /search/issues"] = `{"items": [{"number": 4, "title": "T", "html_url": "h", "draft": true,
	  "repository_url": "` + apiBase + `/repos/acme/widgets", "user": {"login": "sam"}}]}`
	prs, err := Search(context.Background(), "--author=@me")
	if err != nil || len(prs) != 1 {
		t.Fatalf("Search = %+v, %v", prs, err)
	}
	if p := prs[0]; p.Repository.NameWithOwner != "acme/widgets" || p.Author.Login != "sam" || !p.IsDraft {
		t.Errorf("Search = %+v", p)
	}
}

func TestAPIFailedLogLooksLikeGh(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.rest["GET /repos/acme/widgets/actions/jobs/9"] = `{"name": "test", "steps": [{"name": "setup", "conclusion": "success"}, {"name": "go test", "conclusion": "failure"}]}`
	f.rest["GET /repos/acme/widgets/actions/jobs/9/logs"] = "2026-01-01T00:00:00Z ok\r\n2026-01-01T00:00:01Z ##[error]boom\n"
	out, err := FailedLog(context.Background(), dir, "9")
	if err != nil {
		t.Fatal(err)
	}
	if want := "test\tgo test\t2026-01-01T00:00:00Z ok\ntest\tgo test\t2026-01-01T00:00:01Z ##[error]boom"; out != want {
		t.Fatalf("FailedLog = %q", out)
	}
}

func TestAPIGraphQLErrorsKeepData(t *testing.T) {
	f, _ := newFakeAPI(t)
	f.gql["viewer"] = `{"data": {"viewer": {"login": "sam"}}, "errors": [{"message": "Could not resolve"}]}`
	out, err := graphql(context.Background(), "query { viewer { login } }")
	if err == nil || !strings.Contains(out, `"sam"`) {
		t.Fatalf("graphql = %q, %v", out, err)
	}
}

func TestAPIThreadsAndEdits(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.gql["reviewThreads"] = `{"data": {"repository": {"pullRequest": {"reviewThreads": {"nodes": [{"id": "T1", "path": "a.go", "originalLine": 3, "comments": {"nodes": [{"body": "fix"}]}}]}}}}}`
	f.gql["resolveReviewThread"] = `{"data": {}}`
	f.rest["PATCH /repos/acme/widgets/pulls/5"] = `{}`
	f.rest["GET /user"] = `{"id": 1, "login": "sam", "name": "Sam"}`
	ctx := context.Background()
	threads, err := Threads(ctx, dir, 5)
	if err != nil || len(threads) != 1 || threads[0].Line != 3 || threads[0].Comments[0].Author != "ghost" {
		t.Fatalf("Threads = %+v, %v", threads, err)
	}
	if v := f.call("graphql reviewThreads").Body["variables"].(map[string]any); v["owner"] != "acme" || v["n"] != 5.0 {
		t.Errorf("threads variables %v", v)
	}
	if err := ResolveThread(ctx, dir, "T1", "ADDRESSED"); err != nil {
		t.Fatal(err)
	}
	if err := EditBase(ctx, dir, 5, "main"); err != nil {
		t.Fatal(err)
	}
	if b := f.call("PATCH /repos/acme/widgets/pulls/5").Body; b["base"] != "main" {
		t.Errorf("edit body %v", b)
	}
	if u, err := CurrentUser(ctx); err != nil || u.Login != "sam" || u.ID != 1 {
		t.Fatalf("CurrentUser = %+v, %v", u, err)
	}
}

func jsonf(format string, a ...any) string {
	return strings.TrimSpace(fmt.Sprintf(format, a...))
}

func TestAPILinkStack(t *testing.T) {
	const get = "GET /repos/acme/widgets/stacks?pull_request="
	cases := []struct {
		name, below, above, want, sent, err string
	}{
		{"new stack", `[]`, `[]`, "POST /repos/acme/widgets/stacks", "[6 7]", ""},
		{"append to top", `[{"number": 3, "pull_requests": [{"number": 5}, {"number": 6}]}]`, `[]`, "POST /repos/acme/widgets/stacks/3/add", "[7]", ""},
		{"already linked", `[{"number": 3, "pull_requests": [{"number": 6}, {"number": 7}]}]`, `[{"number": 3, "pull_requests": [{"number": 6}, {"number": 7}]}]`, "", "", ""},
		{"below has another on top", `[{"number": 3, "pull_requests": [{"number": 6}, {"number": 9}]}]`, `[]`, "", "", "can't branch"},
		{"above in another stack", `[]`, `[{"number": 4, "pull_requests": [{"number": 7}, {"number": 8}]}]`, "", "", "already in GitHub stack 4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, dir := newFakeAPI(t)
			f.rest[get+"6"], f.rest[get+"7"] = tc.below, tc.above
			f.rest["POST /repos/acme/widgets/stacks"] = `{}`
			f.rest["POST /repos/acme/widgets/stacks/3/add"] = `{}`
			err := LinkStack(context.Background(), dir, 6, 7)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("LinkStack err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if n := len(f.seen); n != 2 {
					t.Errorf("made %d requests, want only the 2 lookups", n)
				}
				return
			}
			if got := fmt.Sprint(f.call(tc.want).Body["pull_requests"]); got != tc.sent {
				t.Errorf("pull_requests = %s, want %s", got, tc.sent)
			}
		})
	}
}

func TestAPILinkStackUnavailable(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.rest["GET /repos/acme/widgets/stacks"] = `{"message": "Not Found"}`
	f.status["GET /repos/acme/widgets/stacks"] = http.StatusNotFound
	if err := LinkStack(context.Background(), dir, 6, 7); err == nil || !strings.Contains(err.Error(), "aren't enabled for acme/widgets") {
		t.Fatalf("LinkStack err = %v", err)
	}
}

func TestSignedOutSkipsCLI(t *testing.T) {
	apiOnly.Store(true)
	t.Cleanup(func() { apiOnly.Store(false) })
	if _, err := Search(context.Background(), "--author=@me"); err != errSignedOut {
		t.Fatalf("Search err = %v", err)
	}
}

func TestAPIExplainsOAuthRestriction(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.gql["pullRequests("] = `{"data": {"repository": null}, "errors": [{"type": "NOT_FOUND", "message": "Could not resolve to a Repository with the name 'acme/widgets'."}]}`
	f.rest["GET /repos/acme/widgets"] = `{"message": "Although you appear to have the correct authorization credentials, the ` + "`acme`" + ` organization has enabled OAuth App access restrictions, meaning that data access to third-parties is limited."}`
	f.status["GET /repos/acme/widgets"] = http.StatusForbidden
	_, err := View(context.Background(), dir, "DEV-1")
	if err == nil || !strings.Contains(err.Error(), "acme hasn't approved Tandem") {
		t.Fatalf("View err = %v", err)
	}
	if got := BlockedOrgs(context.Background()); len(got) != 1 || got[0] != "acme" {
		t.Errorf("BlockedOrgs = %v", got)
	}

	seen := len(f.seen)
	if _, err := View(context.Background(), dir, "DEV-1"); err == nil || len(f.seen) != seen+1 {
		t.Errorf("a repo known to be blocked was probed again: %d requests, err %v", len(f.seen)-seen, err)
	}
	f.status["GET /repos/acme/widgets"] = http.StatusOK
	if got := BlockedOrgs(context.Background()); len(got) != 0 {
		t.Errorf("BlockedOrgs after approval = %v", got)
	}
}

func TestAPIProbesAnUnresolvedRepoOnce(t *testing.T) {
	f, _ := newFakeAPI(t)
	msg := `{"message": "Could not resolve to a Repository with the name 'acme/widgets'."}`
	f.gql["fragment F"] = `{"data": {}, "errors": [` + msg + `,` + msg + `,` + msg + `]}`
	f.rest["GET /repos/acme/widgets"] = `{"message": "Not Found"}`
	f.status["GET /repos/acme/widgets"] = http.StatusNotFound
	Prefetch(context.Background(), []string{"https://github.com/acme/widgets/pull/1", "https://github.com/acme/widgets/pull/2", "https://github.com/acme/widgets/pull/3"})
	if len(f.seen) != 2 {
		t.Errorf("made %d requests, want the query and one probe", len(f.seen))
	}
}

func TestAPIViewReadsEveryPageOfChecks(t *testing.T) {
	f, dir := newFakeAPI(t)
	first := strings.Replace(jsonf(prJSON, 7, "OPEN"), `{"hasNextPage": false}`, `{"hasNextPage": true, "endCursor": "p2"}`, 1)
	f.gql["pullRequest(number"] = `{"data": {"repository": {"pullRequest": ` + strings.Replace(first, "FAILURE", "SUCCESS", 1) + `}}}`
	f.gql["object(oid"] = `{"data": {"repository": {"object": {"statusCheckRollup": {"contexts": {"pageInfo": {"hasNextPage": false}, "nodes": [{"name": "late", "status": "COMPLETED", "conclusion": "FAILURE"}]}}}}}}`
	pr, err := View(context.Background(), dir, "7")
	if err != nil {
		t.Fatal(err)
	}
	if r := pr.Rollup(); r.Pass != 1 || r.Fail != 1 {
		t.Errorf("Rollup = %+v", r)
	}
	if v := f.call("graphql object(oid").Body["variables"].(map[string]any); v["oid"] != "abc" || v["after"] != "p2" {
		t.Errorf("variables %v", v)
	}
	f.gql["object(oid"] = `{"data": {"repository": {"object": {"statusCheckRollup": null}}}}`
	if _, err := View(context.Background(), dir, "7"); err == nil {
		t.Error("a missing page of checks passed as complete")
	}
}

func TestAPIKeepsPlainNotFound(t *testing.T) {
	f, dir := newFakeAPI(t)
	f.gql["pullRequests("] = `{"data": {"repository": null}, "errors": [{"type": "NOT_FOUND", "message": "Could not resolve to a Repository with the name 'acme/widgets'."}]}`
	f.rest["GET /repos/acme/widgets"] = `{"message": "Not Found"}`
	f.status["GET /repos/acme/widgets"] = http.StatusNotFound
	if _, err := View(context.Background(), dir, "DEV-1"); err == nil || !strings.Contains(err.Error(), "Could not resolve") {
		t.Fatalf("View err = %v", err)
	}
	if got := BlockedOrgs(context.Background()); len(got) != 0 {
		t.Errorf("BlockedOrgs = %v", got)
	}
}
