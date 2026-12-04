package prbody

import (
	"strconv"
	"strings"
	"testing"
)

func pr(level int, repo string, n int) Entry {
	return Entry{Level: level, Repo: repo, Number: n, URL: "https://github.com/" + repo + "/pull/" + strconv.Itoa(n)}
}

func TestBlockOrdersByLevel(t *testing.T) {
	got := Block([]Entry{
		pr(3, "acme/monolith", 5521),
		pr(2, "acme/orchestrator", 1873),
		pr(1, "acme/proto", 412),
		pr(2, "acme/connector", 88),
	}, "https://github.com/acme/connector/pull/88", Ticket{Label: "DEV-1 · Retries", URL: "https://acme.atlassian.net/browse/DEV-1"}, Stack{})
	want := startMarker + `
Jira: [DEV-1 · Retries](https://acme.atlassian.net/browse/DEV-1)

### Related PRs — merge in this order

| Step | Repo | PR |
| :-: | --- | --- |
| 1 | ` + "`acme/proto`" + ` | [#412](https://github.com/acme/proto/pull/412) |
| 2 | ` + "`acme/connector`" + ` | **[#88](https://github.com/acme/connector/pull/88) (this PR)** |
| 2 | ` + "`acme/orchestrator`" + ` | [#1873](https://github.com/acme/orchestrator/pull/1873) |
| 3 | ` + "`acme/monolith`" + ` | [#5521](https://github.com/acme/monolith/pull/5521) |

PRs sharing a step can merge in either order.
` + endMarker
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestBlockOmitsNoteWhenStepsAreDistinct(t *testing.T) {
	if got := Block([]Entry{pr(1, "a/b", 1), pr(2, "c/d", 2)}, "", Ticket{}, Stack{}); strings.Contains(got, "either order") || strings.Contains(got, "Jira:") {
		t.Errorf("note or ticket line without cause:\n%s", got)
	}
}

func TestApply(t *testing.T) {
	block := Block([]Entry{pr(1, "a/b", 1)}, "", Ticket{}, Stack{})
	if got := Apply("", block); got != block {
		t.Errorf("empty body: %q", got)
	}
	once := Apply("Fixes retries.\n", block)
	if once != "Fixes retries.\n\n"+block {
		t.Errorf("append: %q", once)
	}
	if twice := Apply(once, block); twice != once {
		t.Errorf("not idempotent: %q", twice)
	}
	newer := Block([]Entry{pr(1, "a/b", 1), pr(2, "c/d", 2)}, "", Ticket{}, Stack{})
	edited := Apply(once+"\n\nTrailing note", newer)
	if strings.Count(edited, startMarker) != 1 || !strings.Contains(edited, "c/d/pull/2") || !strings.HasSuffix(edited, "Trailing note") {
		t.Errorf("replace: %q", edited)
	}
}

func TestBlockSkipsTableForLonePR(t *testing.T) {
	got := Block([]Entry{pr(1, "a/b", 1)}, "https://github.com/a/b/pull/1", Ticket{Label: "DEV-1", URL: "https://x/browse/DEV-1"}, Stack{})
	want := startMarker + "\nJira: [DEV-1](https://x/browse/DEV-1)\n" + endMarker
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestApplyKeepsTextAfterAnOrphanedStartMarker(t *testing.T) {
	block := Block([]Entry{pr(1, "a/b", 1)}, "", Ticket{}, Stack{})
	broken := "Intro\n\n" + strings.Replace(block, endMarker, "", 1) + "\n\nMy notes"
	once := Apply(broken, block)
	twice := Apply(once, block)
	if !strings.Contains(twice, "My notes") {
		t.Errorf("user text lost: %q", twice)
	}
}

func TestBlockListsTheStack(t *testing.T) {
	stack := Stack{At: 1, Parts: []Part{
		{Branch: "DEV-1", Title: "Retries", Number: 6, URL: "https://github.com/a/b/pull/6"},
		{Branch: "DEV-1-2", Title: "Retries", Number: 7, URL: "https://github.com/a/b/pull/7"},
		{Branch: "DEV-1-3"},
	}}
	got := Block([]Entry{pr(1, "a/b", 7)}, "https://github.com/a/b/pull/7", Ticket{}, stack)
	want := startMarker + `
### Stack — part 2 of 3

1. ` + "`DEV-1`" + ` Retries · [#6](https://github.com/a/b/pull/6)
2. **` + "`DEV-1-2`" + ` Retries · [#7](https://github.com/a/b/pull/7) (this part)**
3. ` + "`DEV-1-3`" + `
` + endMarker
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if lone := Block(nil, "", Ticket{}, Stack{Parts: stack.Parts[:1]}); strings.Contains(lone, "Stack") {
		t.Errorf("stack of one rendered:\n%s", lone)
	}
}
