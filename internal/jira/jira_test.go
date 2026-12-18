package jira

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	cases := map[string]string{
		"https://chive.atlassian.net/browse/DEV-3346":                                         "https://chive.atlassian.net/browse/DEV-3346",
		" https://chive.atlassian.net/browse/dev-12?focusedCommentId=1 ":                      "https://chive.atlassian.net/browse/DEV-12",
		"https://chive.atlassian.net/jira/software/projects/DEV/boards/1?selectedIssue=DEV-7": "https://chive.atlassian.net/browse/DEV-7",
	}
	for in, want := range cases {
		r, ok := Parse(in)
		if !ok || r.URL() != want {
			t.Errorf("Parse(%q) = %+v %v, want %s", in, r, ok, want)
		}
	}
	for _, in := range []string{"DEV-1", "https://chive.atlassian.net/browse/", "https://github.com/a/b/pull/1", "ftp://x/browse/DEV-1"} {
		if r, ok := Parse(in); ok {
			t.Errorf("Parse(%q) = %+v, want no match", in, r)
		}
	}
}

func TestKeyInBranch(t *testing.T) {
	cases := map[string]struct {
		key   string
		upper bool
	}{
		"DEV-123":                       {"DEV-123", true},
		"feature/DEV-123":               {"DEV-123", true},
		"feature/DEV-123-user-login":    {"DEV-123", true},
		"dev-42_fix":                    {"DEV-42", false},
		"bugfix/PAY2-7/retry":           {"PAY2-7", true},
		"fix-login-2":                   {"", false},
		"feature/user-identity-mapping": {"", false},
		"DEV-":                          {"", false},
		"xDEV-12":                       {"XDEV-12", false},
		"D-1":                           {"", false},
	}
	for in, want := range cases {
		if key, upper := KeyInBranch(in); key != want.key || (key != "" && upper != want.upper) {
			t.Errorf("KeyInBranch(%q) = %q %v, want %q %v", in, key, upper, want.key, want.upper)
		}
	}
}

func TestIssue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me@example.com" || p != "tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/rest/api/3/issue/DEV-1" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"key":"DEV-1","fields":{"summary":"Price Decimal Formatting","status":{"name":"In Progress"},"issuetype":{"name":"Story"},
			"priority":{"name":"High"},"assignee":{"displayName":"Sam Lee"},"reporter":null,"updated":"2026-10-02T11:04:05.123+0100",
			"description":{"type":"doc","content":[
				{"type":"paragraph","content":[{"type":"text","text":"Prices show "},{"type":"text","text":"two","marks":[{"type":"strong"}]},{"type":"text","text":" decimals."}]},
				{"type":"bulletList","content":[
					{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Hosted page"}]}]},
					{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Ask "},{"type":"mention","attrs":{"text":"@Sam"}}]}]}]},
				{"type":"paragraph","content":[{"type":"inlineCard","attrs":{"url":"https://example.com/spec"}}]}]}}}`))
	}))
	defer srv.Close()
	ref := Ref{Site: srv.URL, Key: "DEV-1"}

	got, err := Client{Site: srv.URL, Email: "me@example.com", Token: "tok"}.Issue(context.Background(), ref)
	want := Issue{Key: "DEV-1", Summary: "Price Decimal Formatting", Type: "Story", Status: "In Progress", Priority: "High", Assignee: "Sam Lee",
		Updated:     time.Date(2026, 10, 2, 10, 4, 5, 123e6, time.UTC),
		Description: "Prices show two decimals.\n\n• Hosted page\n• Ask @Sam\n\nhttps://example.com/spec"}
	if err != nil || !got.Updated.Equal(want.Updated) {
		t.Fatalf("Issue = %+v, %v", got, err)
	}
	got.Updated = want.Updated
	if got != want {
		t.Fatalf("Issue = %#v\nwant    %#v", got, want)
	}
	for _, c := range []Client{{Site: srv.URL}, {Site: srv.URL, Email: "me@example.com", Token: "wrong"}} {
		if _, err := c.Issue(context.Background(), ref); !errors.Is(err, ErrNoAccess) {
			t.Errorf("%+v: err = %v, want ErrNoAccess", c, err)
		}
	}
	other := Client{Site: "https://acme.atlassian.net", Email: "me@example.com", Token: "tok"}
	if _, err := other.Issue(context.Background(), ref); !errors.Is(err, ErrOtherSite) {
		t.Errorf("credentials sent to a site other than the client's: err = %v", err)
	}
}

func TestSearchMoveToAndComment(t *testing.T) {
	var moved, commented, attached string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/3/search/jql":
			if r.URL.Query().Get("jql") != `status = "Ready for Test"` {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"errorMessages":["bad jql"]}`))
				return
			}
			w.Write([]byte(`{"issues":[{"key":"DEV-1","fields":{"summary":"One","status":{"name":"Ready for Test"},"issuetype":{"name":"Story"}},
				"changelog":{"histories":[{"created":"2026-10-01T09:00:00.000+0000","items":[{"field":"status","toString":"Ready for Test"}]},
				{"created":"2026-10-03T09:00:00.000+0000","items":[{"field":"status","toString":"Ready for Test"}]},
				{"created":"2026-10-04T09:00:00.000+0000","items":[{"field":"status","toString":"In Progress"}]}]}},
				{"key":"DEV-2","fields":{"summary":"Two","status":{"name":"Ready for Test"},"issuetype":{"name":"Bug"}}}]}`))
		case r.URL.Path == "/rest/api/3/issue/DEV-1/transitions" && r.Method == http.MethodGet:
			w.Write([]byte(`{"transitions":[{"id":"11","name":"Fix Failed","to":{"name":"Failed Test","statusCategory":{"key":"indeterminate"}}},
				{"id":"21","name":"Confirmed","to":{"name":"Done","statusCategory":{"key":"done"}}}]}`))
		case r.URL.Path == "/rest/api/3/issue/DEV-1/transitions":
			var body struct{ Transition struct{ ID string } }
			json.NewDecoder(r.Body).Decode(&body)
			moved = body.Transition.ID
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/rest/api/3/status":
			w.Write([]byte(`[{"name":"Signoff"},{"name":"Confirm Fix"},{"name":"Signoff"}]`))
		case r.URL.Path == "/rest/api/3/issue/DEV-1/attachments":
			f, h, err := r.FormFile("file")
			if err != nil || r.Header.Get("X-Atlassian-Token") != "no-check" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(f)
			attached = h.Filename + ":" + string(data)
			w.Write([]byte(`[]`))
		case r.URL.Path == "/rest/api/3/issue/DEV-1/comment":
			data, _ := io.ReadAll(r.Body)
			commented = string(data)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := Client{Site: srv.URL, Email: "me@example.com", Token: "tok"}
	ref := Ref{Site: srv.URL, Key: "DEV-1"}

	got, err := c.Search(context.Background(), srv.URL+"/", `status = "Ready for Test"`)
	if err != nil || len(got) != 2 || got[0].Key != "DEV-1" || got[1].Type != "Bug" {
		t.Fatalf("Search = %+v, %v", got, err)
	}
	if want := time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC); !got[0].StatusSince.Equal(want) || !got[1].StatusSince.IsZero() {
		t.Errorf("StatusSince = %v, %v; want %v, zero", got[0].StatusSince, got[1].StatusSince, want)
	}
	if st, err := c.Statuses(context.Background(), srv.URL); err != nil || !slices.Equal(st, []string{"Confirm Fix", "Signoff"}) {
		t.Errorf("Statuses = %v, %v", st, err)
	}
	if q := StatusJQL([]string{"Confirm Fix", "Signoff"}); q != `status in ("Confirm Fix", "Signoff") ORDER BY updated DESC` {
		t.Errorf("StatusJQL = %s", q)
	}
	if _, err := c.Search(context.Background(), srv.URL, "nonsense"); err == nil || !strings.Contains(err.Error(), "bad jql") {
		t.Errorf("bad jql err = %v", err)
	}
	ts, err := c.Transitions(context.Background(), ref)
	if err != nil || len(ts) != 2 || ts[1] != (Transition{ID: "21", Name: "Confirmed", To: "Done", ToCategory: "done"}) {
		t.Fatalf("Transitions = %+v, %v", ts, err)
	}
	if err := c.Transition(context.Background(), ref, "21"); err != nil || moved != "21" {
		t.Errorf("Transition: moved %q, %v", moved, err)
	}
	if err := c.Comment(context.Background(), ref, "Tested on Safari.\nPasses."); err != nil ||
		!strings.Contains(commented, `"text":"Tested on Safari."`) || !strings.Contains(commented, `"text":"Passes."`) {
		t.Errorf("Comment sent %s, %v", commented, err)
	}
	if err := c.Attach(context.Background(), ref, "shot.png", []byte("png")); err != nil || attached != "shot.png:png" {
		t.Errorf("Attach sent %q, %v", attached, err)
	}
}

func TestTextFencesCodeAndTables(t *testing.T) {
	var doc node
	err := json.Unmarshal([]byte(`{"type":"doc","content":[
		{"type":"paragraph","content":[{"type":"text","text":"URLs:"}]},
		{"type":"codeBlock","content":[{"type":"text","text":"┌──┐\n│ a │\n└──┘"}]},
		{"type":"table","content":[
			{"type":"tableRow","content":[
				{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"App"}]}]},
				{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"Production"}]}]}]},
			{"type":"tableRow","content":[
				{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"VPN360"}]}]},
				{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"https://app.vpn360.com"}]}]}]}]},
		{"type":"paragraph","content":[{"type":"text","text":"Done."}]}]}`), &doc)
	if err != nil {
		t.Fatal(err)
	}
	want := "URLs:\n\n```\n┌──┐\n│ a │\n└──┘\n```\n\n```\n" +
		"App    │ Production\n" +
		"───────┼───────────────────────\n" +
		"VPN360 │ https://app.vpn360.com\n```\n\nDone."
	if got := strings.TrimSpace(doc.text()); got != want {
		t.Errorf("text =\n%s\nwant\n%s", got, want)
	}
}

func TestSearchReadsEveryPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("nextPageToken") == "p2" {
			w.Write([]byte(`{"issues":[{"key":"DEV-51"}],"isLast":true}`))
			return
		}
		w.Write([]byte(`{"issues":[{"key":"DEV-1"}],"nextPageToken":"p2","isLast":false}`))
	}))
	defer srv.Close()
	got, err := Client{Site: srv.URL, Email: "me@example.com", Token: "tok"}.Search(context.Background(), srv.URL, "status = Ready")
	if err != nil || len(got) != 2 || got[1].Key != "DEV-51" {
		t.Errorf("Search = %+v, %v", got, err)
	}
}

func TestTextListsActionItems(t *testing.T) {
	var doc node
	err := json.Unmarshal([]byte(`{"type":"doc","content":[
		{"type":"heading","content":[{"type":"text","text":"Acceptance criteria"}]},
		{"type":"taskList","content":[
			{"type":"taskItem","attrs":{"state":"TODO"},"content":[{"type":"text","text":"Login works"}]},
			{"type":"taskList","content":[
				{"type":"taskItem","attrs":{"state":"DONE"},"content":[{"type":"text","text":"With SSO"}]}]},
			{"type":"taskItem","attrs":{"state":"DONE"},"content":[{"type":"text","text":"Logout works"}]}]},
		{"type":"paragraph","content":[{"type":"text","text":"Done."}]}]}`), &doc)
	if err != nil {
		t.Fatal(err)
	}
	want := "Acceptance criteria\n\n- [ ] Login works\n   - [x] With SSO\n- [x] Logout works\n\nDone."
	if got := strings.TrimSpace(doc.text()); got != want {
		t.Errorf("text =\n%s\nwant\n%s", got, want)
	}
}

func TestCreate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Fields map[string]json.RawMessage `json:"fields"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body.Fields["components"]; ok {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"errorMessages":[],"errors":{"components":"Component name 'a/b' is not valid"}}`))
			return
		}
		w.Write([]byte(`{"key":"DEV-9"}`))
	}))
	defer srv.Close()
	c := Client{Site: srv.URL, Email: "e", Token: "t"}
	n := NewIssue{Project: "DEV", Type: "Bug", Summary: "s", Description: "d", Components: []string{"a/b"}}
	if _, err := c.Create(context.Background(), srv.URL, n); err == nil || !strings.Contains(err.Error(), "components: Component name 'a/b' is not valid") {
		t.Errorf("Create with a bad component: err = %v, want Jira's field error", err)
	}
	n.Components = nil
	if r, err := c.Create(context.Background(), srv.URL, n); err != nil || r.Key != "DEV-9" {
		t.Errorf("Create = %+v, %v, want DEV-9", r, err)
	}
}
