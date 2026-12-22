<p align="center">
  <img src="docs/images/icon.png" width="112" alt="">
</p>

<h1 align="center">Tandem</h1>

<p align="center">
  <strong>One change, many repos, moving together.</strong><br>
  A macOS app and CLI for changes that span several repositories: one branch everywhere,<br>
  PRs opened and cross-linked in one go, and merges landing in dependency order.
</p>

<p align="center">
  <a href="https://github.com/Jonezzyboy/tandem/releases/latest"><img src="https://img.shields.io/github/v/release/Jonezzyboy/tandem?label=release" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/macOS-universal-lightgrey" alt="macOS, Apple Silicon and Intel">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8" alt="Go 1.27">
</p>

```sh
brew install --cask Jonezzyboy/tandem/tandem-repos
```

![A change across four repos: ticket and merge order, what needs you, each repo's PR status, and local checks](docs/images/change.png)

## Why

A single piece of work often touches a protobuf repo, two Go services and a PHP
monolith. That means the same branch made four times, four PRs written by hand
and linked to each other, CI checked in four tabs, and remembering which one has
to merge first. Then you bump a `go.mod` after the upstream lands, and do it
all again.

Tandem makes the **change**, not the repo, the thing you work on.

## What it does

| | |
|---|---|
| **One branch, every repo** | Each repo gets the change's branch from a freshly fetched `main`, checked out in your clone or in a worktree. Branches you started by hand are picked up. |
| **Merge order, worked out** | From `go.mod`, `composer.json` and `package.json`, plus any dependency you declare. |
| **Stacked changes** | Split big work into parts that stack on each other, each with its own PRs, linked as a stack on GitHub. |
| **Write the PR once** | One title, description and reviewer list opens every PR, each with a "Related PRs, merge in this order" section kept up to date. |
| **A merge train** | Merges level by level, re-pins downstream Go modules to the merge commit, and waits for CI on the new pin. |
| **One view of everything** | Each repo's local state, PR, CI and review, the PRs waiting on you, and local checks across every repo. |
| **Hand-off to testers** | A link opens the change in a tester's Tandem with every branch and PR filled in. |
| **Stays out of your way** | Notifications for CI, reviews and merges, ⌘K to jump anywhere, Jira status that moves itself, and in-app updates. |

## A tour

### The change

Every repo in the change, in merge order: its branch and local state, and one
status for its PR, CI and review. The ticket, stack and merge order share one
row above it, and anything that needs you (a repo on the wrong branch, a Go pin
to commit, a landed change to clean up) sits in one panel with its fix beside
it. A failing check links to its CI job, with a button to rerun the failed
GitHub Actions jobs and one to show the failed step's last lines in place. Sync, checks, the merge train and sharing live under
**More**. Local checks and the change's history are tabs underneath, as in the
screenshot at the top.

### Stacked changes

When one change is too big for one review, **Stack a part** starts the next part
on top of it: a new branch in each repo, based on the part below. Each part opens
its own PRs, and Tandem links them as a stack on GitHub. The sidebar shows a stack
as one group with a bar for each part's state, with merged parts folded away,
and the stack row shortens a long stack to the parts around the one you're on.

![An eight-part stack: the sidebar group, the stack row, and every part with its state](docs/images/stack.png)

### Your inbox

Review requests, longest-waiting first, then your changes and your open PRs.
PRs that belong to a change open that change, and landed changes can be cleaned
up from here.

![Inbox: PRs waiting on your review, your changes, and housekeeping](docs/images/inbox.png)

### Start a change

Type the ticket or paste its Jira link: the title fills in from Jira, and repos
that already have the branch are listed for you. Pick repos from everything in
your code folder, as branches or worktrees.

![New change: a Jira ticket filled in, three repos picked](docs/images/new-change.png)

### Write once, open every PR

One title, description and reviewer list for the whole change, kept as a draft
until you publish.

- **Markdown with a preview.** Rich text pastes as Markdown, lists continue on
  Enter, and Tab indents.
- **Draft from commits** fills the description from the ticket's opening
  paragraph and each repo's commits.
- **Reviewers** are suggested from who reviewed your recent PRs in these repos,
  then teams, then everyone who can be assigned.
- **A plan per repo** before anything is pushed, including uncommitted files that
  would be left out.

![PR composer: a shared title and description, reviewers, and what happens to each repo in merge order](docs/images/composer.png)

### Review the whole change

**Review diff** (under **More**) shows every repo's committed changes on one
page, in merge order, so you can read the change the way a reviewer will before
you publish. Tick each file as Viewed; a file that changes again comes back
unticked. **Group by folder** folds a folder of similar changes, such as one new string
in every translation file, into one row you read and tick at once.

**Review threads** (under **More**) lists the review comments on every leg's
PR in one place, with resolved ones hidden. Reply, and resolve as Addressed, Won't fix
or Incorrect. **Raise in Jira** files a comment that's out of scope as a Bug in
the change's Jira project, replies with its key and resolves it as won't fix.

### See what a change breaks elsewhere

**API impact** (under **More**) compares each leg's exported Go API before and
after the change, including generated protobuf code, and lists what it removes
or changes. It then searches every repo in your code folders that requires that
module for lines still using it, with **Add to change** for the ones outside
the change.

### Sync with a preview, and undo

**Sync all** fetches every repo and shows the exact git commands it will run,
or why a repo will be left alone, including the files that would conflict with
its base and the commit that changed each one. **Undo sync** puts each rebased repo back on
its old commit until you next publish.

![Sync preview: the git commands per repo, and the ones skipped](docs/images/sync.png)

### Merge in dependency order

The train checks every PR first, so drafts, missing approvals and red CI stop it
before anything merges. Then it merges step by step, showing each PR's progress.
Stopping part-way is safe: running it again carries on.

![Merge train: three steps, each PR's progress, and what blocks the train](docs/images/merge-train.png)

### Change the plan as you go

Forgot a repo? **Add repos** gives it the branch and slots it into the merge
order. **Edit order** shows where each dependency comes from and lets you declare
the ones no manifest knows about yet.

![Edit merge order: the current order, dependencies from manifests, and declared ones](docs/images/edit-order.png)

### Local checks across every repo

`go build`, `go vet` and `go test`, phpstan and phpunit, your `package.json`
scripts, and `buf lint`, for every repo at once. Repos untouched since their
checks last passed are skipped; **Run all** runs everything.

![Local checks: results per repo, an unchanged repo skipped, and a failing test's output](docs/images/checks.png)

### Hand a change to a tester

**Share with a tester** (⌘⇧T) copies a link with the Jira ticket, each repo's
branch and PR, and a note. Opening it starts Tandem in tester mode on that
change, so the tester doesn't hunt for branches or rely on Jira being up to date.
The tester gets what's on GitHub, so the dialog lists any repo with unpushed
commits, a branch not on GitHub or uncommitted files, with a button to push.
The link goes through a small page at `jonezzyboy.github.io/tandem/test/` that
hands off to the app or shows how to install it; the change rides after the `#`,
which browsers never send to a server. A link can only name repos from GitHub
owners the tester already has clones of, since its repos are cloned and built.

When one repo under test is a Go module another one requires, Tandem writes an
untracked `go.work` beside the requiring module, so builds use the checked-out
branch instead of the pinned version. When testing ends it's removed, and any
`go.mod` or `go.sum` a go command rewrote is stashed as `tandem: go.mod/go.sum`. Modules
that vendor, or already have a `go.work`, keep their pinned versions.

<table>
  <tr>
    <td width="50%"><img src="docs/images/share.png" alt="Share with a tester: a note, what the link sets up, and the link"></td>
    <td width="50%"><img src="docs/images/tester.png" alt="Tester view of the shared change: repos, PRs, the note and a checklist from the ticket"></td>
  </tr>
  <tr>
    <td>The developer adds a note and copies the link.</td>
    <td>The tester sees every repo and branch, the note, and a checklist from the ticket, then switches with one click.</td>
  </tr>
</table>

While testing, the page follows the job: set up, test, verdict. The checklist
is the main column, and the verdict stays at the bottom, moving the ticket and
adding your note and screenshots to it. Testers can have several tickets checked
out at once; switching a repo another ticket holds says so first.

![Testing a change: the steps, every repo on its branch, the checklist, and the verdict](docs/images/tester-testing.png)

Tester mode also lists the tickets ready to test, with their PRs and CI.

![Ready to test: tickets in the QA status with their PRs and CI](docs/images/tester-home.png)

### Jump anywhere, set up once

<table>
  <tr>
    <td width="50%"><img src="docs/images/palette.png" alt="Command palette: changes, actions and PRs"></td>
    <td width="50%"><img src="docs/images/setup.png" alt="Setup checklist: mode, git, GitHub CLI, repos, notifications and Jira"></td>
  </tr>
  <tr>
    <td><strong>⌘K</strong> jumps to any change, PR or action.</td>
    <td>A checklist on first launch makes sure git, <code>gh</code> and your repos are ready, with a fix for each.</td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/images/settings.png" alt="Settings: mode, account, repositories and Jira"></td>
    <td width="50%"><img src="docs/images/change-paper.png" alt="The same change in the Paper light theme"></td>
  </tr>
  <tr>
    <td>Settings cover repos, Jira, notifications, editors, shortcuts and updates.</td>
    <td>Nine themes, including Paper for light mode, or follow macOS.</td>
  </tr>
</table>

## Install

```sh
brew install --cask Jonezzyboy/tandem/tandem-repos
gh auth login   # once, if gh isn't signed in yet
```

- **Contents:** the cask installs **Tandem.app** and the **`td` CLI**, at the same
  version. It's universal (Apple Silicon and Intel), and it pulls in `gh`.
- **Updates:** **Update now** in the sidebar or Settings → Updates installs a new
  release and **Restart to update** switches to it. It runs
  `brew upgrade --cask tandem-repos` for the cask's copy, so `td` updates too,
  and otherwise downloads the release's app and checks it against
  `checksums.txt`. Settings can install updates automatically.
- **Use the full name.** A bare `brew install --cask tandem` gets homebrew-cask's
  unrelated Tandem (a virtual office app). homebrew-core's `td` formula (a to-do
  list) also installs a `td` command, so uninstall it first.
- **Signing:** the app is ad-hoc signed, not notarised, so the cask clears the
  quarantine flag on install to avoid a Gatekeeper prompt.

For the CLI alone, or on Linux, run
`go install github.com/jonezzyboy/tandem/cmd/td@latest`, or use a `td_*` archive
from the [releases](https://github.com/Jonezzyboy/tandem/releases). Both the app
and the CLI need `git` and an authenticated `gh`.

### For AI agents

A Claude Code plugin teaches agents to drive `td`: the change model, the
everyday flow, and when to stop and ask before pushing, merging or cleaning up.
Agents read the flags from `td help` and `td <command> -h`, so the plugin
doesn't go stale between releases. Install it with:

```sh
/plugin install tandem --marketplace Jonezzyboy/tandem
```

Or, in a terminal:

```sh
claude plugin marketplace add Jonezzyboy/tandem
claude plugin install tandem@tandem
```

Other agents can read the skill directly: it's
[`plugin/skills/tandem/SKILL.md`](plugin/skills/tandem/SKILL.md).

## Quick start

On first launch, a setup checklist checks for `git`, a signed-in `gh` and your
clones, and offers notifications and Jira. Settings → About opens it again.

**In the app:** click **New change**, give it an ID (your ticket, e.g. `ABC-123`)
and a title, pick the repos, and create it. Commit in your repos as usual. Then:

- **Publish PRs** opens every PR, cross-linked.
- **Run checks** (under **More**) runs local checks everywhere.
- **Merge train** (under **More**) merges in dependency order when they're approved.
- **check out**, next to the change's ID above its title, puts every repo back on
  its branch after you've been elsewhere. It reads **checked out · → main** once
  they're all there.

**From the terminal:**

```sh
td start ABC-123 proto orchestrator connector monolith --title "Add request retries"
# ...commit in each repo as usual...
td status              # where every repo stands, in merge order
td check               # local checks in every repo
td pr --draft          # push and open every PR, cross-linked
td merge               # merge in dependency order (shows the plan, then asks)
td clean               # tidy up once everything has landed (asks first)
```

```text
$ td status
ABC-123  Add request retries  3 of 4 legs blocked
  #  LEG           LOCAL       PR         CHECKS         REVIEW
  1  proto         ↑1 clean    #412       ✓ 3/3          approved
  2  connector     ↑2 clean    #88 draft  ✗ go test      —
  2  orchestrator  ↑3 1 dirty  #1873      ✓ 3/3          awaiting review
  3  monolith      ↑1 clean    #5521      ◌ 1/2 running  changes requested
```

**Already started the work?** If you made the `ABC-123` branch by hand in a few
repos, `td start ABC-123 --existing` finds every clone with that branch, locally
or on origin, and builds the change from them, commits intact. In the app, type
the ID on **New change** (or open **Add repos**) and the repos with the branch
are listed for you to pick.

Inside one of a change's repos you can leave out the ID. A repo in several
changes picks the one it has checked out.

## How it works

- **A change** is a ticket-like ID, which is also the branch name, plus a title
  and a set of repos. It's stored in `~/code/.tandem/<ID>/change.json`
  (`$TANDEM_HOME`). With `$TANDEM_ROOT` set and nothing in `~/code/.tandem`,
  it's `.tandem` in that folder instead, which is also where the App Store
  version keeps changes when you choose a folder other than `~/code`.
- **Each leg** is one repo's part in the change: its branch, its PR and its
  checks. Repos are found as `<vendor>/<repo>` under `~/code` (`$TANDEM_ROOT`).
- **Branches or worktrees:**
  - **Branches (the default):** the branch is checked out in the repo's own clone,
    so services running from it pick the change up. A repo with uncommitted work
    gets the branch but stays where it is. `td switch` (or **check out** in the app) moves
    every repo onto the change, and `td switch --base` moves them back to `main`.
  - **Worktrees (`td start --worktree`, or the toggle on New change):** each repo
    gets a worktree under the change's folder instead, and your clones don't move.
    Repos added later follow the change's mode.
- **Merge order** is recomputed from the manifests each time, plus edges you
  declare with `td link`. A repo that provides a package another requires merges
  first. Cycles are refused.
- **PRs** each carry a Related PRs section between
  `<!-- tandem:related -->` markers. Publishing rewrites only that section, never
  your description. A change with one PR gets just the Jira link, no table.
- **Stacks** split one ticket's work into parts that merge one after another.
  A part (`td stack`, or **Stack a part** in the app) is a change on top of
  another: in repos both share, its branch is cut from, and PR'd into, the part
  below, and every PR lists the stack. Once the part below merges, the part
  moves onto `main` by itself: rebased, pushed with a lease, and its PR
  retargeted. A branch whose open PR already targets another change's branch is
  picked up as a part of it. The merge train and `td clean` wait for the part
  below, and the Jira ticket moves only when the whole stack has merged.

## Commands

| Command | What it does |
|---|---|
| `td start <ID> [repo[:branch]...] [--existing] [--title T] [--worktree]` | Create a change: a branch per repo, checked out (or a worktree each). `repo:branch` gives that repo its own branch, such as an existing one named differently. `--existing` also takes in every repo that already has a branch named `<ID>`. |
| `td add [ID] [repo[:branch]...] [--existing]` | Add repos to a change; the merge order updates. `repo:branch` adopts that branch in the repo instead of the change's. `--existing` adds every repo with the change's branch. |
| `td stack [ID] [repo[:branch]...] [--name N] [--title T]` | Start the next part stacked on a change, named like `ABC-123-2` unless `--name` says otherwise, in the named repos or else all of the change's. |
| `td remove [ID] <repo>...` | Take repos out of a change. Their branches stay. |
| `td branch [ID] [repo:]<branch>` | Point a change at another branch, or with `repo:` just that repo. Repos that already have it (locally or on origin) use it as is; the rest have their current branch renamed. Repos on their own branch keep it when the change's moves. |
| `td switch [ID] [--base]` | Check out the change's branch in every repo, or with `--base` their main branch. |
| `td status [ID] [--offline]` | Local state, PR, CI and review for every repo, in merge order. |
| `td check [ID] [repo...]` | Run local checks, all repos at once. |
| `td sync [ID]` | Fetch every repo, move a part off its merged parent, and rebase the clean ones onto their base. |
| `td pr [ID] [--title] [--body \| --body-file] [--draft] [--ready] [--reviewer a,b] [--force-with-lease] [--dry-run]` | Push, open or update PRs, refresh the Related PRs section in all of them, and with `--ready` take drafts out of draft. `--force-with-lease` pushes branches `td sync` rebased. |
| `td link` / `td unlink [ID] <upstream> <downstream>` | Declare or remove a merge-order edge. |
| `td pin [ID] [--no-commit] [--no-push]` | Point downstream Go repos at their upstream's merge commit, or its pushed commit before it merges, and push. |
| `td merge [ID] [--method squash\|merge\|rebase] [--triage MODEL] [--dry-run] [--yes]` | Run the merge train. |
| `td clean [--yes]` | Switch landed changes back to base and delete their branches. |
| `td path [ID] [repo]`, `td list`, `td version` | Where a repo is, every change, the version. |

`td merge` and `td clean` ask before acting, and need `--yes` when there's no
terminal to ask on.

<details>
<summary><strong>The merge train in detail</strong></summary>

**Preflight.** It checks every PR first. Drafts, missing approvals and failing
checks stop the train before anything merges. Failing CI is tolerated on a repo
the train will re-pin (its upstream is unmerged, or merged but not yet pinned to
the merge commit), since the pin is often the fix.

**Then, level by level:**

1. Wait for the repo's CI to finish green, merge it (`--method squash` by
   default, or `merge` / `rebase`), and wait for GitHub to report it merged.
2. For each Go repo that requires a module just merged, `go get` it at the merge
   commit, commit `go.mod` and `go.sum`, and push. That repo merges only once CI
   has passed on the pushed commit.

**Stopping part-way.** Ctrl-C, a red check or a timeout leaves merged repos
merged, and the next `td merge` skips them and carries on. Composer and npm
dependencies order the train but aren't re-pinned.

**Rerunning flaky CI.** With triage on (Settings, or `td merge --triage nimble`
or `TANDEM_TRIAGE_MODEL`), a red check doesn't stop the train straight away. A
local [Ollama](https://ollama.com) decision model such as
[nimble](https://ollama.com/library/nimble) reads each failed GitHub Actions
job's log and calls it flaky, infra, broken by the pin, or a real regression.
If every failure on the repo is flaky or infra with at least the set confidence
(85% by default), the failed jobs are rerun, once per repo by default. Any other
verdict stops the train as before, with the verdict in the error. The CLI finds
the server at `$OLLAMA_HOST`, else `localhost:11434`.

**Pinning on its own.** `td pin` does step 2 without merging. It pins to the
upstream's merge commit once its PR has merged, otherwise to its pushed branch
(`td pr` pushes it), then pushes the downstream so reviewers see the final
`go.mod`. Private modules need `GOPRIVATE` set as usual.

**When an upstream merges on its own.** The app notices on its next GitHub
refresh and runs `go get` at the merge commit in each open downstream repo that
is on its branch and has no `go.mod`/`go.sum` edits of its own. The update is
left uncommitted, and a banner offers **Commit & push**, so the downstream PRs
can be reviewed and tested against the merged code before the train runs. The
train refuses to start while such an update sits uncommitted.

</details>

<details>
<summary><strong>Cleaning up</strong></summary>

`td clean` (or **Review cleanup** in the Inbox, or **Clean up** on a change
once every PR has landed) lists every change whose PRs have all merged or
closed, with exactly what it would do:
- which repos it would switch back to their base;
- which local branches it would delete;
- which files it would remove.

Nothing happens until you confirm. A change with uncommitted or unpushed work,
or a PR still open, is kept and the reason shown. The branch of a PR that closed
unmerged is also kept.

</details>

<details>
<summary><strong>Local checks</strong></summary>

Detected from the repo root and its immediate subfolders:

| Found | Runs |
|---|---|
| `go.mod` | `go build -o /dev/null ./...`, `go vet ./...`, `go test ./...` |
| `composer.json` + `phpstan.neon(.dist)` / `phpunit.xml(.dist)` | `vendor/bin/phpstan analyse`, `vendor/bin/phpunit` |
| `package.json` scripts `typecheck`, `lint`, `test` | `<npm\|pnpm\|yarn> run <script>` with `CI=true` |
| `buf.yaml` | `buf lint` |

Checks that need `vendor/` or `node_modules/` show as skipped until you install.
A `.tandem.yml` at the repo root replaces detection:

```yaml
checks:
  - name: phpunit
    dir: backend
    run: vendor/bin/phpunit --testsuite unit
```

</details>

<details>
<summary><strong>Settings, editors and shortcuts</strong></summary>

Open Settings with ⌘, or the gear next to your account in the sidebar. It
covers:
- **Mode:** developer or tester.
- **Themes:** Graphite, Paper, Midnight, Forest, High contrast, Blueprint, Riso,
  Abyss and Lacquer, or System to follow macOS.
- **Keyboard shortcuts:** click **Change** and press the new keys.
- **Editors:** which app opens each language.
- **Repositories:** the folders searched for `<owner>/<repo>` clones. With none
  chosen, the app uses `$TANDEM_ROOT` or `~/code`, as `td` does. If you choose
  another folder in the App Store version, set `$TANDEM_ROOT` to it so `td`
  finds the same changes.
- **Notifications:** CI failing or passing, approvals and requested changes,
  merges, `go.mod` updates after an upstream merges, the merge train finishing or
  stopping, and new review requests. Each can be turned off. Clicking one opens
  its change.
- **Jira:** your site and token, and optionally the statuses a change's ticket
  moves to when its PRs open and when its merge train finishes.
- **General:** the merge method, and whether new PRs open as drafts.
- **Updates:** whether a newer release is out (the sidebar says so too), and
  whether to install updates automatically.
- **About:** the version, and the setup checklist.
- **Merge train triage:** the local model that decides whether a red check is
  flaky and worth rerunning, with **Test connection** to check it's pulled and
  answering.

**Open in editor** picks by the repo's manifest (`go.mod` is Go, `composer.json`
is PHP, `package.json` is JS/TS, with root files winning over subfolders). It
opens GoLand, PhpStorm or WebStorm by default. You can choose any installed
editor or a custom command per language, and Other covers everything else and
is the fallback when a chosen app is missing.

| Shortcut | Action |
|---|---|
| ⌘K | Command palette: jump to a change, PR or action |
| ⌘N / ⌘0 / ⌘, / ⌘R | New change / Inbox / Settings / refresh |
| ⌘1–⌘9 | Jump to a change |
| ⌘⇧O | Check out the change in every repo |
| ⌘⇧S / ⌘⇧K | Sync all / run checks |
| ⌘⇧P / ⌘⇧M | Publish PRs / merge train |
| ⌘⇧T | Share with a tester |

Settings are saved to
`~/Library/Application Support/com.openbyte.tandem/settings.json`, and
`TANDEM_CONFIG_DIR` overrides the folder.

</details>

## Development

```sh
go test ./...                                # CLI and core
scripts/build-app.sh                         # desktop/build/bin/Tandem.app, with td inside
cd desktop && wails dev                      # the app with hot reload
cd desktop && go test ./...                  # needs frontend/dist: build the app or run npm run build first
```

The desktop app needs the Wails CLI: `go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0`.

**Layout.**
- `internal/core` computes a change's state and runs its operations.
- `cmd/td` → `internal/cli` and `desktop/` (Wails, with a Svelte frontend) both
  render it.
- `desktop/` is its own Go module, so the CLI never links Wails.
- The app serves each change from a cache and refreshes in the background: local
  git state every 4s for the change on screen (30s while the window is
  unfocused), and GitHub every minute.

**Releasing.** A published GitHub release triggers
`.github/workflows/release.yml`. It builds the `td` archives and the universal
app on macOS 26, attaches them to the release, and rewrites `Casks/tandem-repos.rb`
in [homebrew-tandem](https://github.com/Jonezzyboy/homebrew-tandem).

```sh
scripts/set-version.sh 0.9.0
git commit -am "Release 0.9.0" && git push
gh release create v0.9.0 --generate-notes
```

**Release requirements:**
- The tag must read `v<version>`, matching `desktop/wails.json` and
  `desktop/frontend/package.json`.
- The app must link against the macOS 26 SDK. An older SDK makes macOS 26 draw it
  with legacy window chrome, so the workflow refuses to build.
- The workflow needs a `TAP_TOKEN` secret with write access to the tap.

The screenshots use dummy data: `acme/*` repos and a fictional user.
