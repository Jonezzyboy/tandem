// Package prbody maintains the "Related PRs" block Tandem keeps in every PR
// of a change.
package prbody

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	startMarker = "<!-- tandem:related -->"
	endMarker   = "<!-- /tandem:related -->"
)

type Entry struct {
	Level  int
	Repo   string
	Number int
	URL    string
}

// Ticket is the issue tracker link shown above the table; empty URL omits it.
type Ticket struct {
	Label string
	URL   string
}

// Part is one part of a stacked change, with its PR in the repo the block is
// for; no URL means that part has no PR there.
type Part struct {
	Branch string
	Title  string
	Number int
	URL    string
}

// Stack is the line of parts bottom first, At the index of this PR's part.
type Stack struct {
	Parts []Part
	At    int
}

// Block renders the PRs as a table in merge order, marking self (a PR URL),
// then the stack this PR's change belongs to. A lone PR gets no table and a
// lone part no stack. Links are explicit so GitHub doesn't expand each into
// the shared title.
func Block(entries []Entry, self string, ticket Ticket, stack Stack) string {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Level, b.Level), cmp.Compare(a.Repo, b.Repo))
	})
	var b strings.Builder
	b.WriteString(startMarker + "\n")
	if ticket.URL != "" {
		b.WriteString("Jira: [" + ticket.Label + "](" + ticket.URL + ")\n")
	}
	if len(entries) >= 2 {
		if ticket.URL != "" {
			b.WriteString("\n")
		}
		related(&b, sorted, self)
	}
	if len(stack.Parts) >= 2 {
		if ticket.URL != "" || len(entries) >= 2 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "### Stack — part %d of %d\n\n", stack.At+1, len(stack.Parts))
		for i, p := range stack.Parts {
			line := "`" + p.Branch + "`"
			if p.Title != "" {
				line += " " + p.Title
			}
			if p.URL != "" {
				line += " · [#" + strconv.Itoa(p.Number) + "](" + p.URL + ")"
			}
			if i == stack.At {
				line = "**" + line + " (this part)**"
			}
			fmt.Fprintf(&b, "%d. %s\n", i+1, line)
		}
	}
	b.WriteString(endMarker)
	return b.String()
}

func related(b *strings.Builder, sorted []Entry, self string) {
	b.WriteString("### Related PRs — merge in this order\n\n| Step | Repo | PR |\n| :-: | --- | --- |\n")
	step, shared := 0, false
	for i, e := range sorted {
		if i == 0 || e.Level != sorted[i-1].Level {
			step++
		} else {
			shared = true
		}
		pr := "[#" + strconv.Itoa(e.Number) + "](" + e.URL + ")"
		if e.URL == self {
			pr = "**" + pr + " (this PR)**"
		}
		fmt.Fprintf(b, "| %d | `%s` | %s |\n", step, e.Repo, pr)
	}
	if shared {
		b.WriteString("\nPRs sharing a step can merge in either order.\n")
	}
}

// Apply replaces the block in body, or appends it when absent.
func Apply(body, block string) string {
	// Pair the first end marker with the start nearest before it: an orphaned
	// start left by a deleted end marker must not swallow the text after it.
	if j := strings.Index(body, endMarker); j >= 0 {
		if i := strings.LastIndex(body[:j], startMarker); i >= 0 {
			return body[:i] + block + body[j+len(endMarker):]
		}
	}
	body = strings.TrimRight(body, "\n")
	if body == "" {
		return block
	}
	return body + "\n\n" + block
}
