package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jonezzyboy/tandem/internal/jira"
	"github.com/jonezzyboy/tandem/internal/testrun"
)

// VerdictOption is one of the ticket's transitions offered as a test result.
type VerdictOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	To      string `json:"to"`
	Outcome string `json:"outcome"`
}

// failWords mark a transition that sends a ticket back, whatever its target's
// category says.
var failWords = []string{"fail", "reject", "require change", "reopen", "back to"}

func outcomeOf(t jira.Transition) string {
	text := strings.ToLower(t.Name + " " + t.To)
	for _, w := range failWords {
		if strings.Contains(text, w) {
			return "failed"
		}
	}
	if t.ToCategory == "done" {
		return "passed"
	}
	return "moved"
}

func (a *App) ticketRef(key, url string) (jira.Ref, error) {
	if r, ok := jira.Parse(url); ok {
		return r, nil
	}
	if site := a.Settings().Jira.Site; site != "" {
		return jira.Ref{Site: site, Key: key}, nil
	}
	return jira.Ref{}, errors.New("add your Jira site in Settings to record results")
}

// TesterVerdicts lists the moves key's workflow allows from its status now,
// passes first, as the results a tester can record.
func (a *App) TesterVerdicts(key string) ([]VerdictOption, error) {
	ref, err := a.ticketRef(key, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	ts, err := a.jiraClient().Transitions(ctx, ref)
	if err != nil {
		return nil, err
	}
	out := make([]VerdictOption, len(ts))
	for i, t := range ts {
		out[i] = VerdictOption{ID: t.ID, Name: t.Name, To: t.To, Outcome: outcomeOf(t)}
	}
	rank := map[string]int{"passed": 0, "failed": 1, "moved": 2}
	slices.SortStableFunc(out, func(x, y VerdictOption) int { return rank[x.Outcome] - rank[y.Outcome] })
	return out, nil
}

// Attachment is a file to add to the ticket, its content base64-encoded.
type Attachment struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// VerdictRequest is a test result: the transition to make, a note, whether to
// add the checklist to the comment, and files such as screenshots.
type VerdictRequest struct {
	Key        string       `json:"key"`
	ID         string       `json:"id"`
	Note       string       `json:"note"`
	WithChecks bool         `json:"withChecks"`
	Files      []Attachment `json:"files"`
}

// verdictComment is the comment a verdict adds: the note and the checklist,
// or "" when there's neither.
func verdictComment(note string, checks []testrun.Check) string {
	var parts []string
	if n := strings.TrimSpace(note); n != "" {
		parts = append(parts, n)
	}
	if len(checks) > 0 {
		lines := []string{"Checked:"}
		group := ""
		for _, c := range checks {
			if c.Group != group {
				group = c.Group
				lines = append(lines, "", group+":")
			}
			mark := "[ ]"
			if c.Done {
				mark = "[x]"
			}
			lines = append(lines, mark+" "+c.Text)
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

// VerdictResult is what recording a verdict did. Problems are the parts that
// failed after the ticket moved, such as an attachment Jira refused.
type VerdictResult struct {
	Message  string   `json:"message"`
	Problems []string `json:"problems"`
}

// TesterVerdict moves the ticket under test along the chosen transition,
// comments, attaches the files, and records the verdict for the history.
func (a *App) TesterVerdict(req VerdictRequest) (VerdictResult, error) {
	a.testBusy.Add(1)
	defer a.testBusy.Add(-1)
	id, note := req.ID, req.Note
	a.testMu.Lock()
	locked := true
	defer func() {
		if locked {
			a.testMu.Unlock()
		}
	}()
	st, s, err := a.session(req.Key)
	if err != nil {
		return VerdictResult{}, err
	}
	ref, err := a.ticketRef(s.Key, s.URL)
	if err != nil {
		return VerdictResult{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	c := a.jiraClient()
	ts, err := c.Transitions(ctx, ref)
	if err != nil {
		return VerdictResult{}, err
	}
	i := slices.IndexFunc(ts, func(t jira.Transition) bool { return t.ID == id })
	if i < 0 {
		return VerdictResult{}, fmt.Errorf("%s can't make that move any more: its status may have changed", s.Key)
	}
	t := ts[i]
	files := make([][]byte, len(req.Files))
	for i, f := range req.Files {
		if files[i], err = base64.StdEncoding.DecodeString(f.Data); err != nil {
			return VerdictResult{}, fmt.Errorf("reading %s: %w", f.Name, err)
		}
	}
	if err := c.Transition(ctx, ref, id); err != nil {
		return VerdictResult{}, err
	}
	s.Verdict = &testrun.Verdict{Name: t.Name, To: t.To, Outcome: outcomeOf(t), Note: strings.TrimSpace(note)}
	problems := []string{}
	if err := a.testStore().Save(st); err != nil {
		problems = append(problems, "the verdict wasn't saved: "+err.Error())
	}
	a.mu.Lock()
	a.queue = nil
	a.queueGen++
	a.mu.Unlock()
	// The verdict is recorded; uploads can take minutes and mustn't hold up builds or a finish.
	a.testMu.Unlock()
	locked = false
	out := VerdictResult{Message: s.Key + " moved to " + t.To}
	out.Problems = problems
	var checks []testrun.Check
	if req.WithChecks {
		checks = s.Checks
	}
	// The comment goes first: it carries the tester's reason, which mustn't wait on, or be lost to, a slow upload.
	if text := verdictComment(note, checks); text != "" {
		cctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		err := c.Comment(cctx, ref, text)
		cancel()
		if err != nil {
			out.Problems = append(out.Problems, "the comment wasn't added: "+err.Error())
		} else {
			out.Message += ", with a comment"
		}
	}
	for i, f := range req.Files {
		actx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
		err := c.Attach(actx, ref, f.Name, files[i])
		cancel()
		if err != nil {
			out.Problems = append(out.Problems, f.Name+" wasn't attached: "+err.Error())
		}
	}
	return out, nil
}

type TestFinish struct {
	Steps []testrun.Step `json:"steps"`
	Done  bool           `json:"done"`
}

// TesterFinish puts key's repos under test back on their base. Repos that
// can't go back stay in the session for another try.
func (a *App) TesterFinish(key string) (TestFinish, error) {
	a.testBusy.Add(1)
	defer a.testBusy.Add(-1)
	a.testMu.Lock()
	defer a.testMu.Unlock()
	st, s, err := a.session(key)
	if err != nil {
		return TestFinish{}, err
	}
	for _, r := range s.Repos {
		a.stopBuilds(r.Name)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	steps, left := testrun.End(ctx, s)
	out := TestFinish{Steps: steps, Done: len(left) == 0}
	if out.Done {
		st.History = append([]testrun.Record{s.Record()}, st.History...)
		st.Sessions = slices.DeleteFunc(st.Sessions, func(x *testrun.Session) bool { return x == s })
	} else {
		s.Repos = left
	}
	// Saved first: the session's stashes are already restored, so it must not outlive a failed share drop.
	if err := a.testStore().Save(st); err != nil {
		return out, err
	}
	a.mu.Lock()
	a.queue = nil
	a.queueGen++
	a.mu.Unlock()
	if out.Done {
		if err := a.dropShare(key); err != nil {
			return out, err
		}
	}
	return out, nil
}

var (
	acceptanceHeading = regexp.MustCompile(`(?i)^(acceptance criteria|acceptance|to test|test plan|testing|how to test|steps to test)\b`)
	listItem          = regexp.MustCompile(`^(?:• |[0-9]+\. |- \[[ xX]\] |[-*] )(.+)`)
	// leadIn is a sentence introducing a list, such as "For the order page we
	// will need to consider…": the part that names the section is kept.
	leadIn = regexp.MustCompile(`(?i)^(?:for|on|in)\s+(?:the\s+)?(.+?)(?:,?\s+(?:we|you|it)\s+(?:will\s+|should\s+|must\s+)?(?:need|have|want)\s+to\b.*)?$`)
)

const sectionMax = 60

// section names the list a lead-in line introduces.
func section(line string) string {
	line = strings.TrimRight(strings.TrimSpace(line), ".…:- ")
	if m := leadIn.FindStringSubmatch(line); m != nil {
		line = m[1]
	}
	if r := []rune(line); len(r) > sectionMax {
		line = strings.TrimSpace(string(r[:sectionMax-1])) + "…"
	}
	if line != "" {
		r, n := utf8.DecodeRuneInString(line)
		line = string(unicode.ToUpper(r)) + line[n:]
	}
	return line
}

// checklist picks what to try out of a ticket's description: the list under an
// acceptance-criteria or testing heading, or failing that every top-level list
// item, each grouped under the line that introduces its list. Nested items
// belong to their parent.
func checklist(desc string) []testrun.Check {
	var all, under []testrun.Check
	in, found, inList := false, false, false
	group, lead := "", ""
	for line := range strings.SplitSeq(desc, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := listItem.FindStringSubmatch(line)
		switch {
		case m != nil:
			if !inList {
				group, inList = section(lead), true
			}
			c := testrun.Check{Group: group, Text: strings.TrimSpace(m[1])}
			all = append(all, c)
			if in {
				c.Group = ""
				under = append(under, c)
			}
		case strings.HasPrefix(line, " "):
		case acceptanceHeading.MatchString(strings.TrimSpace(line)):
			in, found, inList, lead = true, true, false, ""
		default:
			in, inList, lead = false, false, line
		}
	}
	out := all
	if found {
		out = under
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return append([]testrun.Check{}, out...)
}
