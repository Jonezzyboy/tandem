package core

import (
	"context"
	"strings"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

// maxPatch is the largest file patch kept; lockfiles and generated code run far past it.
const maxPatch = 256 << 10

// FileDiff is one file's changes on a leg's branch since it left its base.
type FileDiff struct {
	Path     string `json:"path"`
	Added    int    `json:"added"`
	Deleted  int    `json:"deleted"`
	Patch    string `json:"patch"`
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"tooLarge"`
}

// LegDiff lists what the change's branch changes in l, as its PR will show:
// commits only, against the point it forked from its base.
func LegDiff(ctx context.Context, c *change.Change, l *change.Leg) ([]FileDiff, error) {
	out, err := gitx.Run(ctx, l.Dir(), "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-M", l.BaseRef+"..."+c.BranchOf(l))
	if err != nil {
		return nil, err
	}
	return splitPatch(out), nil
}

func splitPatch(patch string) []FileDiff {
	var files []FileDiff
	for chunk := range strings.SplitSeq(patch, "\ndiff --git ") {
		chunk = strings.TrimPrefix(chunk, "diff --git ")
		if chunk == "" {
			continue
		}
		files = append(files, parseFile("diff --git "+chunk))
	}
	return files
}

func parseFile(chunk string) FileDiff {
	f := FileDiff{Patch: chunk}
	head, _, _ := strings.Cut(chunk, "\n")
	// "diff --git a/P b/P": both halves match unless renamed, and a rename has its own line.
	if s := strings.TrimPrefix(head, "diff --git a/"); len(s) > 3 {
		f.Path = s[:(len(s)-3)/2]
	}
	inHunk := false
	for line := range strings.SplitSeq(chunk, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case !inHunk && strings.HasPrefix(line, "rename to "):
			f.Path = strings.TrimPrefix(line, "rename to ")
		case !inHunk && strings.HasPrefix(line, "Binary files "):
			f.Binary = true
		case inHunk && strings.HasPrefix(line, "+"):
			f.Added++
		case inHunk && strings.HasPrefix(line, "-"):
			f.Deleted++
		}
	}
	if len(f.Patch) > maxPatch {
		f.Patch, f.TooLarge = "", true
	}
	return f
}
