package core

import (
	"regexp"
	"strings"
	"time"
)

// CILog is the tail of a failed GitHub Actions job's log.
type CILog struct {
	Step  string   `json:"step"`
	Lines []string `json:"lines"`
	// Total is the failed steps' line count before tailing.
	Total int `json:"total"`
}

var ansi = regexp.MustCompile(`(?:\x1b|\^\[)\[[0-9;]*[A-Za-z]`)

// TailFailedLog keeps the last n lines of `gh run view --log-failed` output,
// whose lines are "job<TAB>step<TAB>timestamp text", up to its last error:
// what follows is the runner's post-job cleanup.
func TailFailedLog(raw string, n int) CILog {
	var out CILog
	end := -1
	for line := range strings.SplitSeq(strings.TrimRight(raw, "\n"), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		text := strings.TrimPrefix(parts[2], "\ufeff")
		if ts, rest, ok := strings.Cut(text, " "); ok {
			if _, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				text = rest
			}
		} else if _, err := time.Parse(time.RFC3339Nano, text); err == nil {
			text = ""
		}
		text = ansi.ReplaceAllString(text, "")
		if strings.HasPrefix(text, "##[group]") || text == "##[endgroup]" {
			continue
		}
		// gh names the step UNKNOWN STEP when it can't match the log to one.
		if parts[1] != "UNKNOWN STEP" {
			out.Step = parts[1]
		}
		if strings.HasPrefix(text, "##[error]") {
			end = len(out.Lines) + 1
		}
		out.Lines = append(out.Lines, strings.TrimPrefix(text, "##[error]"))
	}
	if end > 0 {
		out.Lines = out.Lines[:end]
	}
	out.Total = len(out.Lines)
	if len(out.Lines) > n {
		out.Lines = out.Lines[len(out.Lines)-n:]
	}
	return out
}
