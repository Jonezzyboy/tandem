package gh

import (
	"context"
	"testing"
)

func TestDecodeBatch(t *testing.T) {
	out := `{"data":{
	  "p0":{"pullRequest":{"number":1,"url":"u0","state":"OPEN","reviewDecision":null,"mergeCommit":null,
	    "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":false},
	      "nodes":[{"name":"build","status":"COMPLETED","conclusion":"FAILURE"},{"context":"ci/legacy","state":"SUCCESS"}]}}}}]}}},
	  "p1":{"pullRequest":null},
	  "p2":{"pullRequest":{"number":3,"state":"OPEN","commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":true},"nodes":[]}}}}]}}},
	  "p3":{"pullRequest":{"number":4,"state":"MERGED","mergeCommit":{"oid":"abc"},"commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}}}
	},"errors":[{"type":"NOT_FOUND"}]}`
	got := map[string]*PR{}
	decodeBatch([]byte(out), []string{"a", "b", "c", "d"}, got)
	if len(got) != 2 {
		t.Fatalf("decoded %d PRs, want a and d only: %v", len(got), got)
	}
	if r := got["a"].Rollup(); got["a"].Number != 1 || r.Fail != 1 || r.Pass != 1 {
		t.Errorf("a = %+v, rollup %+v", got["a"], r)
	}
	if got["d"].MergeSHA() != "abc" || got["d"].StatusCheckRollup != nil {
		t.Errorf("d = %+v", got["d"])
	}
}

func TestPrefetchSkipsNonGitHubURLs(t *testing.T) {
	ctx := Prefetch(context.Background(), []string{"https://ghe.example.com/o/r/pull/1", ""})
	if _, ok := PrefetchedAt(ctx); !ok {
		t.Fatal("ctx carries no prefetch")
	}
	if _, ok := Cached(ctx, "https://ghe.example.com/o/r/pull/1"); ok {
		t.Error("cached a PR it never read")
	}
}
