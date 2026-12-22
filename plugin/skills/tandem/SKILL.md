---
name: tandem
description: "Use when work spans several repos as one change, or when a repo, branch or PR belongs to a Tandem change: starting a multi-repo change, adding repos, stacking parts, checking status, running checks, opening cross-linked PRs, syncing/rebasing, pinning Go modules, running the merge train, or cleaning up. Also use when the user mentions Tandem, `td`, a change ID used as a branch in several repos, a stack part, or the merge train. Covers the `td` CLI's model, safe usage and gotchas."
---

# Tandem (`td`)

Tandem runs one change across many repos: one ID (usually a Jira key such as
`DEV-1234`) is the branch name in every repo, the PRs are cross-linked, and they
merge in dependency order. `td` is the CLI; the macOS app reads the same records,
so anything done with `td` shows up there.

## Source of truth for flags

Flags change between releases. Run these rather than trusting memory:

```sh
td help              # every command, one line each
td <command> -h      # that command's usage and flags
td version
```

If `td` is missing, or `td help` doesn't start with "work on one change across
many repos" (homebrew-core's unrelated to-do `td` also installs a `td`), tell
the user rather than installing unasked. The install is
`brew install --cask Jonezzyboy/tandem/tandem-repos` (app and CLI), or
`go install github.com/jonezzyboy/tandem/cmd/td@latest` for the CLI alone.
Both need `git` and a signed-in `gh`.

## Model

- **Change:** an ID (also the branch), a title, and its repos. Stored at
  `$TANDEM_HOME/<ID>/change.json` (default `~/code/.tandem`, or `.tandem` under
  `$TANDEM_ROOT` when that's where the changes are). Never edit that
  file by hand; use `td`.
- **Leg:** one repo's part of a change: its branch, PR and checks. Repos are
  `<vendor>/<repo>` clones under `$TANDEM_ROOT` (default `~/code`). Use
  `repo:branch` to give one repo its own branch.
- **Branches vs worktrees:** by default the branch is checked out in the repo's
  own clone, and a repo with uncommitted work keeps its current branch, with a
  warning. A change started with `--worktree` gives each repo a worktree under
  the change's folder instead. `td path [ID] [repo]` prints where a leg actually
  lives, so `cd "$(td path DEV-1 api)"` rather than guessing.
- **Merge order:** inferred from manifests (`go.mod`, `composer.json`,
  `package.json`), plus edges declared with `td link`. A provider merges before
  what requires it. `td status` lists legs in that order, numbered by level.
- **Stacks:** `td stack` starts the next part (default ID `<ID>-2`, `-3`…),
  cut from and PR'd into the part below in shared repos. Once the part below
  merges, `td sync` (or the app) moves it onto `main`.
- **Related PRs:** each PR body has a section between `<!-- tandem:related -->`
  markers that `td pr` rewrites. Text outside the markers is never touched;
  don't hand-edit inside them.

## Picking the change

`[ID]` is optional. Without it, `td` uses the change whose repo you're in,
preferring the one whose branch is checked out there, or the only change there
is. When working from outside a leg, or when several changes share a repo, pass
the ID explicitly.

## Everyday flow

```sh
td start DEV-1 api web proto --title "Add retries"   # or --existing to adopt branches already made
# commit in each repo as usual (git, not td)
td status            # local state, PR, CI, review per leg, in merge order (--offline skips GitHub)
td check             # each repo's local checks, all at once
td pr --dry-run      # preview: exits non-zero if any leg would fail
td pr --draft        # push and open/update every PR, cross-linked
td sync              # fetch, move stacked parts off merged parents, rebase clean legs
td pr --force-with-lease   # after a sync rebased branches
```

Other commands: `add`, `remove` (branches stay), `branch` (repoint a change or
one leg), `switch` / `switch --base`, `link` / `unlink`, `pin`, `merge`,
`clean`, `list`. Check `-h` for each.

## Rules for agents

- **Ask before anything that publishes or merges:** `td pr` (pushes and edits
  GitHub), `td pin` (commits and pushes unless `--no-commit`/`--no-push`),
  `td merge`, `td clean`. Run the `--dry-run` form first and show the user the
  plan.
- **Never pass `--yes`** to `td merge` or `td clean` unless the user asked for
  that exact run. Without a terminal they refuse instead of asking, which is
  the safe outcome; report it and let the user decide.
- `td clean` deletes local branches and switches repos back to base. It keeps
  anything with uncommitted or unpushed work or an open PR, but still confirm
  first.
- Commit with plain `git` in each leg; `td` doesn't commit your work (only
  `td pin` commits `go.mod`/`go.sum`).
- Don't rebase or force-push legs by hand when `td sync` +
  `td pr --force-with-lease` will do it; they keep stacks and PR bases right.
- Follow the repo's own commit, branch and PR conventions; the change ID is the
  branch, so ticket-named branches come for free.

## Merge train (`td merge`)

Preflight first: drafts, missing approvals, failing checks, unpushed or
out-of-date branches stop it before anything merges. Then level by level: wait
for green CI, merge (`--method squash|merge|rebase`), and `go get` each Go
dependant at the merge commit, commit and push it before that one merges.
Stopping part-way leaves merged PRs merged; rerunning carries on. `--triage
MODEL` lets a local Ollama model rerun flaky CI once. Composer and npm
dependencies order the train but aren't re-pinned.

## Gotchas

- An all-digit ID is refused (gh reads it as a PR number), as are IDs git can't
  use as a branch (`HEAD`, a trailing `.`).
- `td status` can show a leg blocked because the repo is on another branch:
  `td switch` puts every repo back on the change.
- The desktop app refreshes GitHub on its own and may auto-run `go get` after an
  upstream merges, leaving `go.mod` changes uncommitted on purpose. Don't
  discard them; the train refuses to start until they're committed.
- More detail: the README at https://github.com/Jonezzyboy/tandem.
