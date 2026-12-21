<script lang="ts">
  import { onDestroy, onMount, tick as flush } from 'svelte'
  import { fly, scale } from 'svelte/transition'
  import { enter, pop } from '@lib/motion'
  import { armer, copier } from '@lib/copy.svelte'
  import { api } from '@lib/api'
  import { ago, reviewLabel, slackMessage } from '@lib/format'
  import { app, checkOut, fail, loadCleanPlan, loadHistory, log, navigate, switching as switchingIds, checkingLegs } from '@lib/state.svelte'
  import { editorLabel, prefs, shortcutFor } from '@lib/settings.svelte'
  import { keycaps } from '@lib/keys'
  import type { CILog, CleanItem, JiraTicket, LegView, PRView } from '@lib/types'
  import Description from './Description.svelte'
  import ShareDialog from './ShareDialog.svelte'
  import SyncDialog from './SyncDialog.svelte'
  import Composer from './Composer.svelte'
  import TrainDialog from './TrainDialog.svelte'
  import AddReposDialog from './AddReposDialog.svelte'
  import StackDialog from './StackDialog.svelte'
  import EdgesDialog from './EdgesDialog.svelte'
  import CleanDialog from './CleanDialog.svelte'
  import DiffDialog from './DiffDialog.svelte'
  import ImpactDialog from './ImpactDialog.svelte'
  import ThreadsDialog from './ThreadsDialog.svelte'
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'
  import StackBar from './StackBar.svelte'

  let { id }: { id: string } = $props()

  const view = $derived(app.views[id])
  const checks = $derived(app.checks[id] ?? [])
  const activity = $derived(app.activity[id] ?? [])
  const levels = $derived.by(() => {
    const byLevel = new Map<number, LegView[]>()
    for (const l of view?.legs ?? []) byLevel.set(l.level, [...(byLevel.get(l.level) ?? []), l])
    return [...byLevel.entries()].sort((a, b) => a[0] - b[0]).map(([, legs]) => legs)
  })
  const failingChecks = $derived(checks.filter((c) => c.state === 'fail'))
  const checkLegs = $derived([...new Set(checks.map((c) => c.leg))])

  const goEdges = $derived((view?.edges ?? []).filter((e) => e.kind === 'go').length)
  const trainRunning = $derived(app.trains[id]?.running ?? false)

  const landed = $derived(!!view?.remote && view.legs.length > 0 && view.legs.every((l) => l.pr?.state === 'MERGED'))
  const cleanItem = $derived((app.cleanPlan ?? []).find((c) => c.id === id))
  // A landed stack is cleaned whole: every part that's ready goes with this one.
  const cleanItems = $derived.by(() => {
    if (!cleanItem?.ready) return []
    const parts = (view?.stack ?? []).map((p) => p.id)
    return (app.cleanPlan ?? []).filter((c) => c.ready && (c.id === id || parts.includes(c.id)))
  })
  // Held apart from the plan, which drops the change as soon as it's cleaned.
  let cleaning = $state<CleanItem[] | null>(null)
  let discarding = $state(false)
  $effect(() => {
    if (landed) loadCleanPlan()
  })
  function closeClean() {
    cleaning = null
    discarding = false
    if (!app.changes.some((c) => c.id === id)) navigate({ name: 'inbox' })
  }

  let planningDiscard = $state(false)
  async function planDiscard() {
    planningDiscard = true
    try {
      cleaning = [await api.discardPlan(id)]
      discarding = true
    } catch (e) {
      fail(e)
    } finally {
      planningDiscard = false
    }
  }

  let jira = $state<JiraTicket | null>(null)

  let ticketOpen = $state(false)
  // Primitives, so Jira is reread when the link changes or GitHub is reread (Refresh, ⌘R, the minute
  // poll), not on every local view update.
  const ticketLink = $derived(view?.ticket ?? '')
  const remoteAt = $derived(view?.remoteAt ?? '')
  let jiraFor = ''
  $effect(() => {
    const link = ticketLink
    void remoteAt
    // A reread keeps the details on screen; a new link clears the old ticket's.
    if (link !== jiraFor) {
      jira = null
      jiraFor = link
    }
    if (!link) return
    let live = true
    api.jiraLookup(link).then((t) => { if (live) jira = t }).catch(() => {})
    return () => { live = false }
  })
  const ticketKey = $derived(view?.ticket ? view.ticket.split('/').pop() : '')
  const slackText = $derived(view ? slackMessage(ticketKey || view.titlePrefix, view.title || jira?.summary || '', view.legs.map((l) => ({ repo: l.repo, url: l.pr?.url ?? '', level: l.level }))) : '')

  let ticketDraft = $state<string | null>(null)
  async function saveTicket() {
    if (ticketDraft === null) return
    try {
      await api.setTicket(id, ticketDraft.trim())
      ticketDraft = null
    } catch (e) {
      fail(e)
    }
  }
  function ticketKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter') saveTicket()
    else if (e.key === 'Escape') ticketDraft = null
  }

  let branchDraft = $state<string | null>(null)
  async function saveBranch() {
    if (branchDraft === null) return
    const next = branchDraft.trim()
    branchDraft = null
    if (!next || next === view?.branch) return
    try {
      await api.setBranch(id, next)
    } catch (e) {
      // Reopen with the text so a busy or rejected change can be retried.
      branchDraft ??= next
      fail(e)
    }
  }
  function branchKey(e: KeyboardEvent) {
    if (e.key === 'Enter') saveBranch()
    else if (e.key === 'Escape') branchDraft = null
  }

  // legBranch edits one repo's branch: leg is its name.
  let legBranch = $state<{ leg: string; value: string } | null>(null)
  async function saveLegBranch() {
    if (!legBranch) return
    const { leg, value } = legBranch
    const next = value.trim()
    legBranch = null
    if (!next || next === view?.legs.find((l) => l.name === leg)?.branch) return
    try {
      await api.setLegBranch(id, leg, next)
    } catch (e) {
      legBranch ??= { leg, value: next }
      fail(e)
    }
  }
  function legBranchKey(e: KeyboardEvent) {
    if (e.key === 'Enter') saveLegBranch()
    else if (e.key === 'Escape') legBranch = null
  }

  let titleDraft = $state<string | null>(null)
  function editTitle() {
    titleDraft = view?.title ?? ''
  }
  async function saveTitle() {
    if (titleDraft === null) return
    const next = titleDraft.trim()
    titleDraft = null
    if (next === (view?.title ?? '')) return
    try {
      await api.rename(id, next)
    } catch (e) {
      titleDraft ??= next
      fail(e)
    }
  }
  function titleKey(e: KeyboardEvent) {
    if (e.key === 'Enter') saveTitle()
    else if (e.key === 'Escape') titleDraft = null
  }
  function selectAll(el: HTMLInputElement) {
    el.focus()
    el.select()
  }

  const ownCount = $derived((view?.legs ?? []).filter((l) => l.branch !== view?.branch).length)
  const ownBranches = $derived(ownCount > 0)
  const unreadPRs = $derived((view?.legs ?? []).filter((l) => !l.pr && l.prError))
  const offBranch = $derived(landed ? [] : (view?.legs ?? []).filter((l) => !l.onBranch))
  // Commit & push switches an off-branch leg onto the branch and back.
  const pinLegs = $derived((view?.legs ?? []).filter((l) => l.pins?.length))
  const pinsByUpstream = $derived.by(() => {
    const out = new Map<string, { rev: string; legs: string[] }>()
    for (const l of pinLegs) for (const p of l.pins!) {
      const u = out.get(p.upstream) ?? { rev: p.rev, legs: [] }
      if (!u.legs.includes(l.name)) u.legs.push(l.name)
      out.set(p.upstream, u)
    }
    return [...out].map(([upstream, u]) => ({ upstream, ...u }))
  })
  const pinProblems = $derived(pinLegs.filter((l) => l.onBranch).flatMap((l) => l.pins!.filter((p) => !p.applied).map((p) => `${l.name}: ${pinProblem(p)}`)))
  const unpublished = $derived((view?.legs ?? []).some((l) => !l.pr || l.pr.draft))
  // What stands between the change and the merge train, beside its button.
  const trainState = $derived.by(() => {
    const legs = view?.legs ?? []
    if (!legs.some((l) => l.pr)) return { tone: 'muted', short: 'open PRs first', full: 'The merge train needs open PRs: open them with Open PRs.' }
    if (legs.every((l) => l.pr?.state === 'MERGED')) return { tone: 'ok', short: 'merged', full: 'Every PR has merged.' }
    if (!view?.remote) return { tone: 'muted', short: 'reading GitHub…', full: '' }
    const lines = legs.filter((l) => l.blockers.length).map((l) => `${l.name}: ${l.blockers.join(', ')}`)
    if (!lines.length) return { tone: 'ok', short: 'ready', full: 'Every PR is ready to merge.' }
    return { tone: 'warn', short: lines.length === 1 ? lines[0] : `${lines.length} legs blocked`, full: lines.join('\n') }
  })
  const switching = $derived(switchingIds[id] ?? false)
  const switchTo = (toBase: boolean) => checkOut(id, toBase)

  let addOpen = $state(false)
  let stackOpen = $state(false)
  const stack = $derived(view?.stack ?? [])
  // The stack's own name lives on its first part, apart from that part's title.
  const stackOwnName = $derived(app.changes.find((c) => c.id === stack[0]?.id)?.stackTitle ?? '')
  let stackDraft = $state<string | null>(null)
  async function saveStackName() {
    if (stackDraft === null || !stack.length) return
    const next = stackDraft.trim()
    stackDraft = null
    if (next === stackOwnName) return
    const root = app.changes.find((c) => c.id === stack[0].id)
    const was = root?.stackTitle ?? ''
    if (root) root.stackTitle = next
    try {
      await api.renameStack(stack[0].id, next)
    } catch (e) {
      if (root) root.stackTitle = was
      fail(e)
    }
  }
  function stackNameKey(e: KeyboardEvent) {
    if (e.key === 'Enter') saveStackName()
    else if (e.key === 'Escape') stackDraft = null
  }
  const onTop = $derived(!stack.length || stack[stack.length - 1].id === id)
  let edgesOpen = $state(false)
  const removeArm = armer(4000)
  onDestroy(removeArm.stop)

  async function removeLeg(name: string) {
    if (!removeArm.confirm(name)) return
    try {
      log(id, await api.removeLeg(id, name), 'muted')
    } catch (e) {
      fail(e)
    }
  }

  let refreshing = $state(false)
  async function refresh() {
    refreshing = true
    try {
      await api.refresh(id)
    } catch (e) {
      fail(e)
    } finally {
      refreshing = false
    }
  }

  let syncing = $state(false)
  let pinning = $state(false)
  let committingPins = $state(false)
  const checking = $derived(checkingLegs[id] ?? null)
  let now = $state(Date.now())
  const tick = setInterval(() => (now = Date.now()), 1000)
  onDestroy(() => clearInterval(tick))
  const jiraFacts = $derived(jira && !jira.error
    ? [['Status', jira.status], ['Type', jira.type], ['Priority', jira.priority], ['Assignee', jira.assignee || 'Unassigned'], ['Reporter', jira.reporter],
       ['Updated', jira.updated ? `${ago(jira.updated, now)} ago` : '']].filter(([, v]) => v)
    : [])

  let shareOpen = $state(false)

  // Change-scoped shortcuts arrive from App's keymap as tandem:command events.
  function onCommand(e: Event) {
    const command = (e as CustomEvent<string>).detail
    if (command === 'refresh') {
      if (view && !refreshing) refresh()
      return
    }
    if (!view || app.palette || app.composer || app.trainOpen || shareOpen || syncOpen || diffOpen || impactOpen || threadsOpen || cleaning || stackOpen || addOpen || edgesOpen) return
    switch (command) {
      case 'shareTester':
        shareOpen = true
        break
      case 'syncAll':
        if (!syncing) syncOpen = true
        break
      case 'runChecks':
        if (toolchain && checking === null) runChecks()
        break
      case 'publishPRs':
        app.composer = true
        break
      case 'mergeTrain':
        if (view.legs.some((l) => l.pr)) app.trainOpen = true
        break
      case 'checkOut':
        if (!view.worktrees && !switching) switchTo(false)
        break
    }
  }
  let syncOpen = $state(false)
  let diffOpen = $state(false)
  let impactOpen = $state(false)
  let threadsOpen = $state(false)
  let undoLegs = $state<string[]>([])
  let undoing = $state(false)
  const loadUndo = () => api.canUndoSync(id).then((l) => (undoLegs = l)).catch(() => {})

  async function undoSync() {
    undoing = true
    try {
      for (const r of await api.undoSync(id)) log(id, `${r.leg}: ${r.message}`, r.ok ? 'ok' : 'warn')
    } catch (e) {
      fail(e)
    } finally {
      undoing = false
      loadUndo()
    }
  }

  // Publishing ends the window in which a sync can be undone, and a queued sync opens one once the lock frees.
  $effect(() => {
    if (!app.composer && !app.busy[id]) loadUndo()
  })

  // Changes once a day, so the grouping below reruns at midnight rather than every tick of now.
  const today = $derived(new Date(now).toDateString())
  // Activity entries grouped under a heading per day.
  const activityDays = $derived.by(() => {
    const days: { label: string; items: typeof activity }[] = []
    // By date, as a day around a clock change isn't 24 hours.
    const day = new Date(today)
    day.setDate(day.getDate() - 1)
    const yesterday = day.toDateString()
    for (const a of activity) {
      const d = new Date(a.at).toDateString()
      const label = d === today ? 'Today' : d === yesterday ? 'Yesterday' : new Date(a.at).toLocaleDateString([], { weekday: 'short', day: 'numeric', month: 'short' })
      if (days.at(-1)?.label !== label) days.push({ label, items: [] })
      days.at(-1)!.items.push(a)
    }
    return days
  })

  onMount(() => {
    loadHistory(id).catch(fail)
    window.addEventListener('tandem:command', onCommand)
    return () => window.removeEventListener('tandem:command', onCommand)
  })

  function tone(l: LegView): 'ok' | 'warn' | '' {
    if (l.localError || l.prError || (l.pr && (l.pr.fail > 0 || l.pr.review === 'CHANGES_REQUESTED'))) return 'warn'
    if (l.pr && l.pr.state === 'MERGED') return 'ok'
    if (l.pr && l.pr.review === 'APPROVED' && l.pr.fail === 0 && l.pr.pending === 0) return 'ok'
    return ''
  }

  function localText(l: LegView): { text: string; warn: boolean } {
    if (l.localError) return { text: l.localError, warn: true }
    const parts: string[] = []
    if (l.ahead) parts.push(`↑${l.ahead}`)
    if (l.behind) parts.push(`↓${l.behind}`)
    if (!l.onBranch) return { text: [parts.join(' '), `repo is on ${l.current || 'a detached HEAD'}`].filter(Boolean).join(' · '), warn: true }
    const detail = l.dirty ? `${l.dirty} uncommitted` : l.behind ? `behind ${l.base}` : l.ahead ? 'clean' : 'no commits yet'
    return { text: [parts.join(' '), detail].filter(Boolean).join(' · '), warn: l.dirty > 0 || l.behind > 0 }
  }

  function localTitle(l: LegView): string {
    const lines = []
    if (l.ahead) lines.push(`↑${l.ahead}: ${l.ahead === 1 ? 'a commit' : `${l.ahead} commits`} on ${l.branch} not yet on ${l.base}`)
    if (l.behind) lines.push(`↓${l.behind}: ${l.base} has ${l.behind === 1 ? 'a commit' : `${l.behind} commits`} this branch doesn't; Sync all rebases onto it`)
    if (l.dirty) lines.push(`${l.dirty} uncommitted: files changed but not committed, which Publish PRs leaves out`)
    if (!l.onBranch) lines.push(`The repo has ${l.current || 'a detached HEAD'} checked out, not ${l.branch}`)
    return lines.join('\n') || 'Local state of the repo, watched every few seconds'
  }

  function chipTitle(l: LegView): string {
    const t = tone(l)
    return t === 'ok' ? `${l.repo}: ready to merge` : t === 'warn' ? `${l.repo}: needs attention, see its row below` : l.repo
  }

  async function sync() {
    syncing = true
    try {
      const results = await api.sync(id)
      for (const r of results) log(id, `${r.leg}: ${r.message}`, r.ok ? 'muted' : 'warn')
    } catch (e) {
      fail(e)
    } finally {
      syncing = false
      loadUndo()
    }
  }

  async function pin() {
    pinning = true
    try {
      const results = await api.pin(id)
      for (const r of results) log(id, `Pin ${r.leg} ← ${r.module}: ${r.message}`, r.status === 'pinned' ? 'ok' : r.status === 'already' ? 'muted' : 'warn')
    } catch (e) {
      fail(e)
    } finally {
      pinning = false
    }
  }

  async function commitPins() {
    committingPins = true
    try {
      const results = await api.commitPins(id)
      for (const r of results) log(id, `${r.leg}: ${r.message}`, r.ok ? 'ok' : 'warn')
    } catch (e) {
      fail(e)
    } finally {
      committingPins = false
    }
  }

  function pinProblem(p: NonNullable<LegView['pins']>[number]): string {
    return p.error || 'go.mod has other uncommitted edits: commit or discard them'
  }

  // Run checks skips legs unchanged since they last passed; one leg's run, and
  // Run all, always run everything.
  async function runChecks(leg = '', all = false) {
    checkingLegs[id] = leg || '*'
    tab = 'checks'
    app.checks[id] = leg ? checks.filter((c) => c.leg !== leg) : []
    try {
      const results = await api.check(id, leg, !leg && !all)
      const failed = results.filter((r) => r.state === 'fail').length
      const passed = results.filter((r) => r.state === 'pass').length
      const unchanged = results.filter((r) => r.name === 'unchanged').length
      log(id, `Checks${leg ? ` on ${leg}` : ''}: ${passed} passed, ${failed} failed${unchanged ? `, ${unchanged} leg${unchanged === 1 ? '' : 's'} unchanged` : ''}`, failed ? 'warn' : 'ok')
    } catch (e) {
      fail(e)
    } finally {
      checkingLegs[id] = null
    }
  }

  // The PR's most pressing state leads; the other of CI and review follows as detail.
  function status(pr: PRView): { tone: 'ok' | 'warn' | 'muted'; text: string; detail: string } {
    if (pr.state !== 'OPEN') return { tone: pr.state === 'MERGED' ? 'ok' : 'muted', text: pr.state === 'MERGED' ? 'Merged' : 'Closed', detail: '' }
    const review = reviewLabel(pr.review)
    const total = pr.pass + pr.fail + pr.pending
    const ci = total === 0 ? 'No checks' : pr.fail > 0 ? (pr.failing ?? []).join(', ') || `${pr.fail} failing`
      : pr.pending > 0 ? `${pr.pending} of ${total} running` : `${pr.pass}/${total} passing`
    if (pr.fail > 0) return { tone: 'warn', text: ci, detail: review }
    if (pr.review === 'CHANGES_REQUESTED') return { tone: 'warn', text: review, detail: ci }
    if (pr.pending > 0) return { tone: 'muted', text: ci, detail: review }
    return { tone: pr.review === 'APPROVED' ? 'ok' : 'muted', text: review, detail: ci }
  }

  let rerunning = $state<Record<string, boolean>>({})

  // Keyed by the job URL, which changes when a rerun starts a new job.
  let ciLogs = $state<Record<string, CILog | { error: string }>>({})
  let ciOpen = $state<Record<string, boolean>>({})
  const isActionsJob = (url: string) => /^https:\/\/github\.com\/.+\/actions\/runs\/\d+\/job\/\d+/.test(url)
  function toggleLog(l: LegView) {
    ciOpen[l.name] = !ciOpen[l.name]
    if (!ciOpen[l.name]) return
    for (const fc of l.pr?.failedChecks ?? []) {
      if (!isActionsJob(fc.url) || ciLogs[fc.url]) continue
      api.failedLog(id, l.name, fc.url).then((g) => (ciLogs[fc.url] = g)).catch((e) => (ciLogs[fc.url] = { error: String(e) }))
    }
  }
  async function rerun(leg: string) {
    rerunning[leg] = true
    try {
      await api.rerunFailed(id, leg)
    } catch (e) {
      fail(e)
    } finally {
      rerunning[leg] = false
    }
  }

  const keys = (action: string) => keycaps(shortcutFor(action)).join('')
  const legsBehind = $derived((view?.legs ?? []).filter((l) => l.behind).length)
  const held = $derived(app.busy[id] ?? '')
  const queued = $derived((app.queued[id] ?? 0) > 0)
  const busy = $derived(syncing || refreshing || planningDiscard || checking !== null || trainRunning || !!held)
  const busyText = $derived(syncing ? 'Syncing…' : refreshing ? 'Refreshing from GitHub…' : planningDiscard ? 'Preparing to delete…'
    : checking !== null ? 'Running checks…' : trainRunning ? 'Merge train running…' : held ? `Busy with ${held}…` : undefined)
  const conflictLegs = $derived((view?.legs ?? []).filter((l) => l.conflicts?.length))
  // Sync rebases a part's legs onto its parent's branch like any other base.
  const restackLegs = $derived((view?.legs ?? []).filter((l) => l.parentPart && l.behind > 0 && l.onBranch && !l.conflicts?.length))
  const restackParents = $derived([...new Set(restackLegs.map((l) => l.parentPart))])
  const attention = $derived((view ? [offBranch.length > 0, pinLegs.length > 0, !!view.graphError, conflictLegs.length > 0, restackLegs.length > 0, unreadPRs.length > 0] : []).filter(Boolean).length)
  const trainReady = $derived(trainState.short === 'ready' && !trainRunning)

  // Commands that push or switch every repo ask by a second click.
  const arm = armer()
  onDestroy(arm.stop)

  const clip = copier()
  onDestroy(clip.stop)

  // The App Store version can't run the user's toolchain: no checks or pins.
  const toolchain = $derived(!prefs.sandboxed)
  let tab = $state<'checks' | 'activity'>(prefs.sandboxed ? 'activity' : 'checks')
  const tabs: Record<string, HTMLButtonElement> = $state({})
  async function tabKey(e: KeyboardEvent) {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight' && e.key !== 'Home' && e.key !== 'End') return
    e.preventDefault()
    if (!toolchain) return
    tab = e.key === 'Home' ? 'checks' : e.key === 'End' ? 'activity' : tab === 'checks' ? 'activity' : 'checks'
    await flush()
    tabs[tab]?.focus()
  }
</script>

{#if !view}
  <div class="page" aria-busy="true" aria-label="Loading {id}">
    <header>
      <div class="heading">
        <span class="sk sk-meta"></span>
        <span class="sk sk-title"></span>
      </div>
    </header>
    <div class="sk sk-context"></div>
    <div class="legs">
      {#each [0, 1, 2] as i (i)}<div class="sk-row"></div>{/each}
    </div>
  </div>
{:else}
  <div class="page">
    <header style="--wails-draggable: drag">
      <div class="meta mono">
        {#if view.ticket}
          <button class="link ticket-id" onclick={() => api.openURL(view.ticket)} title="Open {ticketKey} in Jira" style="--wails-draggable: no-drag">{ticketKey || view.id}<Icon name="external" size={11} /></button><span>·</span>
          {#if jira?.status}<span>Jira: {jira.status}</span><span>·</span>{/if}
        {:else}
          {#if view.id !== view.branch}<span class="accent">{view.id}</span><span>·</span>{/if}
          {#if ticketDraft === null}<button class="link" onclick={() => (ticketDraft = '')} style="--wails-draggable: no-drag">link Jira</button><span>·</span>{/if}
        {/if}
        {#if branchDraft !== null}
          <input class="input mono small" bind:value={branchDraft} use:selectAll onkeydown={branchKey} onblur={saveBranch}
            aria-label="Branch" style="--wails-draggable: no-drag" /><span>·</span>
        {:else}
          <button class="link branch-btn" onclick={() => (branchDraft = view.branch)} style="--wails-draggable: no-drag"
            title="The change's branch: click to point it at another; one that doesn't exist yet is renamed from {view.branch}.{ownCount ? ` Repos on their own branch keep it; click a repo's branch below to change just that one.` : ''}"><Icon name="branch" size={11} />{view.branch}</button><span>·</span>
          {#if ownCount}<span title={view.legs.filter((l) => l.branch !== view.branch).map((l) => `${l.name}: ${l.branch}`).join('\n')}>{ownCount} repo{ownCount === 1 ? '' : 's'} on {ownCount === 1 ? 'its' : 'their'} own branch</span><span>·</span>{/if}
        {/if}
        {#if view.worktrees}
          <span title="Each repo has its own worktree under the change, so the clones stay on their branches">worktrees</span>
        {:else if view.legs.length}
          {#if offBranch.length === 0}
            <span class="ok">checked out</span>
            <span>·</span>
            <button class="link" class:warn={arm.armed === 'base'} disabled={switching} style="--wails-draggable: no-drag"
              onclick={() => arm.confirm('base') && switchTo(true)}
              title="Switch every repo to {view.legs[0].base}">{switching ? 'switching…' : arm.armed === 'base' ? `Switch every repo to ${view.legs[0].base}?` : `Switch to ${view.legs[0].base}`}</button>
          {:else}
            <span class="warn">not checked out</span>
          {/if}
        {:else}
          <span>no repos yet</span>
        {/if}
      </div>
      <div class="heading">
        {#if titleDraft !== null}
          <input class="title-input" bind:value={titleDraft} use:selectAll onkeydown={titleKey} onblur={saveTitle}
            placeholder="Untitled change" aria-label="Change title" style="--wails-draggable: no-drag" />
        {:else}
          <h1><button class="title-btn" class:untitled={!view.title} onclick={editTitle} title="Rename" style="--wails-draggable: no-drag">{view.title || 'Untitled change'}</button></h1>
        {/if}
      </div>
      <div class="actions" style="--wails-draggable: no-drag">
        {#if held}
          <span class="small held" role="status">Busy with {held}{queued ? ' · yours runs next' : ''}</span>
        {/if}
        <span class="small train {trainState.tone}" title={trainState.full}>Merge train: {trainState.short}</span>
        <Menu label="More actions" buttonLabel="More actions{failingChecks.length ? `, ${failingChecks.length} checks failing` : ''}" title={busyText}>
          {#snippet trigger()}{#if busy}<Icon name="running" size={14} spin />{/if}More{#if failingChecks.length}<span class="warn">· {failingChecks.length} failing</span>{/if}<span class="caret"><Icon name="chevron-down" size={14} /></span>{/snippet}
          {#snippet children(close)}
            <div role="group" aria-label="Branches">
              <div class="menu-heading eyebrow" aria-hidden="true">Branches</div>
              {#if !unpublished && trainReady}
                <button role="menuitem" onclick={() => { close(); app.composer = true }} title="Push branches and update PR descriptions">
                  <span class="label">Update PRs…</span>
                  <span class="keys">{keys('publishPRs')}</span>
                </button>
              {/if}
              <button role="menuitem" disabled={syncing} onclick={() => { close(); syncOpen = true }} title="Preview, then rebase each clean leg onto its base">
                <span class="label">{syncing ? 'Syncing…' : 'Sync all…'}</span>
                {#if legsBehind}<span class="hint">{legsBehind} {legsBehind === 1 ? 'leg' : 'legs'} behind</span>{/if}
                <span class="keys">{keys('syncAll')}</span>
              </button>
              {#if undoLegs.length && !syncing}
                <button role="menuitem" disabled={undoing} onclick={() => { close(); undoSync() }}
                  title="Put {undoLegs.join(', ')} back on the commits they had before the last sync"><span class="label">{undoing ? 'Undoing…' : 'Undo sync'}</span></button>
              {/if}
              <button role="menuitem" disabled={!view.legs.some((l) => l.pr)} onclick={() => { close(); app.trainOpen = true }} title={trainState.full}>
                <span class="label">{trainRunning ? 'Train running…' : 'Merge train…'}</span>
                <span class="keys">{keys('mergeTrain')}</span>
              </button>
            </div>
            <div role="separator"></div>
            <div role="group" aria-label="Review">
              <div class="menu-heading eyebrow" aria-hidden="true">Review</div>
              <button role="menuitem" onclick={() => { close(); diffOpen = true }} title="Every leg's committed changes in merge order, with a Viewed tick per file">
                <span class="label">Review diff…</span>
              </button>
              <button role="menuitem" disabled={!view.legs.some((l) => l.pr)} onclick={() => { close(); threadsOpen = true }} title="Review comments on every leg's PR, to reply to and resolve in one place">
                <span class="label">Review threads…</span>
              </button>
              <button role="menuitem" onclick={() => { close(); impactOpen = true }} title="Exported Go API this change removes or changes, and the repos that still use it">
                <span class="label">API impact…</span>
              </button>
              {#if toolchain}
                <button role="menuitem" disabled={checking !== null} onclick={() => { close(); runChecks() }} title="Runs checks in legs changed since their checks last passed">
                  <span class="label">{checking === '*' ? 'Running checks…' : 'Run checks'}</span>
                  {#if failingChecks.length}<span class="hint warn">{failingChecks.length} failing</span>{/if}
                  <span class="keys">{keys('runChecks')}</span>
                </button>
              {/if}
            </div>
            <div role="separator"></div>
            <div role="group" aria-label="Share">
              <div class="menu-heading eyebrow" aria-hidden="true">Share</div>
              <button role="menuitem" onclick={() => { close(); shareOpen = true }}>
                <span class="label">Share with a tester…</span>
                <span class="keys">{keys('shareTester')}</span>
              </button>
              {#if slackText}
                <button role="menuitem" onclick={() => clip.copy(slackText)} title={slackText}>
                  <span class="label">Copy for Slack</span>
                  {#if clip.copied}<span class="hint ok">Copied</span>{/if}
                </button>
              {/if}
              {#if onTop && view.legs.length}
                <button role="menuitem" onclick={() => { close(); stackOpen = true }} title="Stack a part: the next PRs for this ticket, on top of {view.branch}">
                  <span class="label">Stack a part on this…</span>
                </button>
              {/if}
            </div>
            <div role="separator"></div>
            <button role="menuitem" disabled={refreshing} onclick={() => { close(); refresh() }}
              title={view.remote ? `GitHub last read ${ago(view.remoteAt, now)} ago; local git state is watched every few seconds` : 'GitHub not read yet'}>
              <span class="label">{refreshing ? 'Refreshing…' : 'Refresh from GitHub'}</span>
              <span class="keys">{keys('refresh')}</span>
            </button>
            <button role="menuitem" class="danger-item" disabled={planningDiscard} onclick={() => { close(); planDiscard() }}>
              <span class="label">Delete change…</span>
            </button>
          {/snippet}
        </Menu>
        {#if unpublished}
          <button class="btn primary" onclick={() => (app.composer = true)} title="Open or publish PRs ({keys('publishPRs')})">
            <Icon name="send" />{view.legs.some((l) => !l.pr) ? 'Open PRs' : 'Mark PRs ready'}
          </button>
        {:else if trainReady}
          <button class="btn primary" onclick={() => (app.trainOpen = true)} title="Every PR is ready to merge ({keys('mergeTrain')})">
            <Icon name="send" />Merge train
          </button>
        {:else}
          <button class="btn" onclick={() => (app.composer = true)} title="Push branches and update PR descriptions ({keys('publishPRs')})">
            <Icon name="send" />Update PRs
          </button>
        {/if}
      </div>
    </header>

    <section class="context" aria-label="Context">
      <div class="segs">
        <!-- First, so a stack's part buttons stay put while switching between parts. -->
        {#if stack.length}
          <div class="seg">
            <span class="eyebrow">Stack</span>
            {#if stackDraft !== null}
              <input class="input stack-name-input" bind:value={stackDraft} use:selectAll onkeydown={stackNameKey} onblur={saveStackName}
                placeholder={stack[0].title || 'Untitled change'} aria-label="Stack name" />
            {:else}
              <button class="link stack-name" onclick={() => (stackDraft = stackOwnName)}
                title="Rename the stack. Its first part keeps its own title; leave it empty to use that title">{stackOwnName || stack[0].title || 'Untitled change'}</button>
            {/if}
            <StackBar {stack} current={id} onnext={onTop ? () => (stackOpen = true) : undefined} />
          </div>
        {/if}
        {#if view.ticket || ticketDraft !== null}
          <div class="seg ticket-seg" class:editing={ticketDraft !== null}>
            <span class="eyebrow">Ticket</span>
            {#if ticketDraft !== null}
              <input class="input mono ticket-input" bind:value={ticketDraft} use:selectAll onkeydown={ticketKeydown}
                placeholder="Jira key or link; leave empty to unlink" aria-label="Jira ticket" />
              <button class="btn small" onclick={() => (ticketDraft = null)}>Cancel</button>
              <button class="btn small primary" onclick={saveTicket}>Save</button>
            {:else}
              <button class="link ticket-title" onclick={() => api.openURL(view.ticket)}
                title="{view.ticket} · shown in every PR’s description">{jira?.summary || view.ticket.replace('https://', '')}</button>
              {#if jira?.error}<span class="muted small clip" title={jira.error}>{jira.error}</span>{/if}
              {#if jira && !jira.error}
                <button class="link small disclosure" aria-expanded={ticketOpen} aria-controls="cv-ticket-details" onclick={() => (ticketOpen = !ticketOpen)}>Details<Icon name="chevron-down" size={14} /></button>
              {:else}
                <button class="link small nowrap" onclick={() => (ticketDraft = view.ticket)}>Change link</button>
              {/if}
            {/if}
          </div>
        {/if}
        <div class="seg order-seg mono" title={view.edges.length === 0 ? 'No dependencies found: legs can merge in any order'
          : `${view.edges.filter((e) => e.via).length} inferred from manifests${view.edges.some((e) => !e.via) ? `, ${view.edges.filter((e) => !e.via).length} declared` : ''}`}>
          <span class="eyebrow" title="Repos merge left to right: each one waits for those it depends on. Repos grouped together can merge in any order.">Merge order</span>
          <span class="order-names">
            {#each levels as legs, i}
              {#if i > 0}<span class="muted" aria-label="then">→</span>{/if}
              <span>{#each legs as l, j (l.repo)}{#if j}{', '}{/if}<span class={tone(l)} title={chipTitle(l)}>{l.name}</span>{/each}</span>
            {:else}
              <span class="muted">no repos yet</span>
            {/each}
          </span>
        </div>
        <div class="context-tools">
          {#if goEdges > 0 && toolchain}
            <button class="btn small" class:warn={arm.armed === 'pin'} onclick={() => arm.confirm('pin') && pin()} disabled={pinning}
                    title="Point downstream Go legs at their upstream leg's merge commit (or pushed commit before it merges), then commit and push go.mod/go.sum">{pinning ? 'Re-pinning…' : arm.armed === 'pin' ? 'Commit & push go.mod pins?' : 'Re-pin'}</button>
          {/if}
          <button class="link small" onclick={() => (edgesOpen = true)} title="See why each repo is where it is, and declare or remove dependencies">Edit order</button>
        </div>
      </div>
      {#if ticketOpen && jira && !jira.error && ticketDraft === null}
        <div class="ticket-details" id="cv-ticket-details">
          <dl>
            {#each jiraFacts as [label, value] (label)}<div><dt class="eyebrow">{label}</dt><dd>{value}</dd></div>{/each}
          </dl>
          {#if jira.description}
            <div class="ticket-desc selectable"><Description text={jira.description} /></div>
          {:else}
            <p class="muted small">No description.</p>
          {/if}
          <div><button class="btn small" onclick={() => (ticketDraft = view.ticket)}>Change link</button></div>
        </div>
      {/if}
    </section>

    {#if landed}
      <section class="landed" aria-label="Landed" in:fly={enter()}>
          <div class="item">
            <span class="pop" in:scale={pop(80)}><Icon name="check" color="var(--ok)" /></span>
            <span class="grow-text">
              {#if cleanItem?.ready}
                Every PR has landed. Clean up deletes {cleanItems.length > 1 ? `the branches of all ${cleanItems.length} parts of this stack` : "this change's branches"}{cleanItems.some((c) => c.switches.length) ? ', switches repos back to their base' : ''} and removes {cleanItems.length > 1 ? 'them' : 'it'} from My changes.
              {:else if cleanItem}
                Every PR has landed, but it can't be cleaned up yet: <span class="warn">{cleanItem.reason}</span>
              {:else}
                Every PR has landed. Checking what cleaning up would remove…
              {/if}
            </span>
            {#if cleanItem?.ready}
              <button class="btn small" onclick={() => (cleaning = cleanItems)}><Icon name="close" size={14} />{cleanItems.length > 1 ? 'Clean up stack' : 'Clean up'}</button>
            {:else}
              <button class="btn small" disabled={app.cleanLoading} onclick={loadCleanPlan}><Icon name="refresh" size={14} spin={app.cleanLoading} />Recheck</button>
            {/if}
          </div>
      </section>
    {/if}

    {#if attention > 0}
      <section class="tray" aria-label="Needs attention" in:fly={enter()}>
        <div class="tray-head"><span class="tray-dot" aria-hidden="true"></span>{attention} {attention === 1 ? 'thing needs' : 'things need'} you</div>
        {#if offBranch.length > 0}
          <div class="item">
            <Icon name="branch" color="var(--warn)" />
            <div class="grow-text">
              {offBranch.length} of {view.legs.length} repos {offBranch.length === 1 ? "isn't" : "aren't"} on {#if ownBranches}their branch{:else}<span class="mono">{view.branch}</span>{/if}, so local services there run other code:
              <ul class="off-list">
                {#each offBranch as l (l.repo)}
                  <li><span class="mono">{l.name}</span> <span class="muted">on <span class="mono">{l.current || 'a detached HEAD'}</span>{#if ownBranches}, not <span class="mono">{l.branch}</span>{/if}</span></li>
                {/each}
              </ul>
            </div>
            <button class="btn small" disabled={switching} onclick={() => switchTo(false)} title="Check out {ownBranches ? 'its branch' : view.branch} in every repo ({keys('checkOut')})">
              <Icon name="sync" size={14} spin={switching} />Switch to {ownBranches ? 'their branches' : view.branch}
            </button>
          </div>
        {/if}
        {#if pinLegs.length > 0}
          <div class="item">
            <Icon name="sync" color="var(--warn)" />
            <div class="grow-text">
              {#each pinsByUpstream as u (u.upstream)}
                <div><span class="mono">{u.upstream}</span> merged: pin it at <span class="mono">{u.rev.slice(0, 7)}</span> in <span class="mono">{u.legs.join(', ')}</span></div>
              {/each}
              {#each pinProblems as text, i (i)}
                <div class="small warn selectable">{text}</div>
              {/each}
            </div>
            {#if toolchain}
              <button class="btn small primary" disabled={committingPins} onclick={commitPins}>
                <Icon name="send" size={14} spin={committingPins} />Commit & push
              </button>
            {:else}
              <span class="small muted">Run <span class="mono">td pin</span> in Terminal</span>
            {/if}
          </div>
        {/if}
        {#if conflictLegs.length > 0}
          <div class="item">
            <Icon name="alert" color="var(--warn)" />
            <div class="grow-text">
              {#each conflictLegs as l (l.repo)}
                <div><span class="mono">{l.name}</span> will conflict with <span class="mono">{l.base}</span> on <span class="mono selectable" title={l.conflicts?.join('\n')}>{l.conflicts?.slice(0, 3).join(', ')}</span>{#if (l.conflicts?.length ?? 0) > 3}{' '}<span class="muted">and {(l.conflicts?.length ?? 0) - 3} more</span>{/if}</div>
              {/each}
              <div class="small muted">Sync leaves {conflictLegs.length === 1 ? 'it' : 'them'} as they are: rebase by hand before the merge train gets there.</div>
            </div>
          </div>
        {/if}
        {#if restackLegs.length > 0}
          <div class="item">
            <Icon name="branch" color="var(--warn)" />
            <div class="grow-text">
              <span class="mono">{restackParents.join(', ')}</span> {restackParents.length === 1 ? 'has' : 'have'} new commits that <span class="mono">{restackLegs.map((l) => l.name).join(', ')}</span> {restackLegs.length === 1 ? "doesn't" : "don't"} have yet.
            </div>
            <button class="btn small" disabled={syncing} onclick={() => (syncOpen = true)} title="Preview, then rebase onto the part below">
              <Icon name="sync" size={14} spin={syncing} />Restack
            </button>
          </div>
        {/if}
        {#if unreadPRs.length > 0}
          <div class="item">
            <Icon name="alert" color="var(--warn)" />
            <div class="grow-text">
              Couldn't read {unreadPRs.length === 1 ? 'a PR' : `${unreadPRs.length} PRs`} from GitHub:
              <ul class="off-list">
                {#each unreadPRs as l (l.repo)}
                  <li><span class="mono">{l.name}</span> <span class="muted selectable">{l.prError}</span></li>
                {/each}
              </ul>
            </div>
            {#if unreadPRs.some((l) => l.prError?.includes("hasn't approved Tandem"))}
              <button class="btn small" onclick={() => api.requestGitHubAccess().catch(fail)}>Request access<Icon name="external" size={12} /></button>
            {/if}
          </div>
        {/if}
        {#if view.graphError}
          <div class="item">
            <Icon name="alert" color="var(--warn)" />
            <span class="grow-text selectable">{view.graphError}</span>
          </div>
        {/if}
      </section>
    {/if}

    <section class="legs" aria-label="Legs">
      <div class="row head eyebrow">
        <div title="Each repo in the change is a leg">Leg</div>
        <div title="The change's branch into the repo's base, and what's local: ↑ commits to push, ↓ commits to sync, uncommitted files">Branch · local</div>
        <div title="The repo's pull request on GitHub">PR</div>
        <div title="CI and the review decision on the PR, from GitHub: the more pressing one first">Status</div>
        <div class="head-tools"><button class="btn small add" onclick={() => (addOpen = true)}><Icon name="plus" size={14} />Add repos</button></div>
      </div>
      {#each view.legs as l (l.repo)}
        {@const local = localText(l)}
        {@const editor = editorLabel(l.lang)}
        <div class="row" class:warnrow={tone(l) === 'warn'}>
          <div class="stack">
            <span class="mono strong" title={l.repo}>{l.name}</span>
            {#if l.blockers.length}<span class="small warn" title="What has to change before the merge train can merge this PR">{l.blockers.join(' · ')}</span>{:else if view.remote && l.pr}<span class="small ok" title="Nothing stops the merge train merging this PR">ready</span>{/if}
          </div>
          <div class="stack">
            {#if legBranch?.leg === l.name}
              <input class="input mono leg-branch" bind:value={legBranch.value} use:selectAll onkeydown={legBranchKey} onblur={saveLegBranch} aria-label="Branch for {l.name}" />
            {:else}
              <span class="mono branch-line"><button class="link mono quiet" onclick={() => (legBranch = { leg: l.name, value: l.branch })}
                title="{l.branch}&#10;Click to point {l.name} alone at another branch; one that doesn't exist yet is renamed from it">{l.branch}</button><span class="base">→ {l.base}</span></span>
            {/if}
            <span class="small" class:warn={local.warn} class:muted={!local.warn} title={localTitle(l)}>{local.text}</span>
          </div>
          <div class="stack">
            {#if l.pr}
              <a href={l.pr.url} class="mono" onclick={(e) => { e.preventDefault(); api.openURL(l.pr!.url) }}>#{l.pr.number}</a>
            {:else if l.prError}
              <span class="small warn" title={l.prError}>GitHub error</span>
            {:else}
              <span class="muted">{view.remote ? 'not opened' : '—'}</span>
            {/if}
          </div>
          <div class="cell">
            {#if l.pr}
              {@const s = status(l.pr)}
              <span class="dot {s.tone}" aria-hidden="true"></span>
              <div class="stack">
                {#if l.pr.state === 'OPEN' && l.pr.failedChecks?.length}
                  <span class="failed">
                    {#each l.pr.failedChecks as fc, i (i)}
                      {#if i}<span class="warn">{', '}</span>{/if}{#if fc.url.startsWith('https://')}<a href={fc.url} class="warn" title="Open the failing job"
                        onclick={(e) => { e.preventDefault(); api.openURL(fc.url) }}>{fc.name}</a>{:else}<span class="warn">{fc.name}</span>{/if}
                    {/each}
                  </span>
                {:else}
                  <span class:warn={s.tone === 'warn'}>{s.text}</span>
                {/if}
                {#if s.detail}<span class="small muted">{s.detail}</span>{/if}
              </div>
              {#if l.pr.state === 'OPEN' && l.pr.failedChecks?.some((f) => isActionsJob(f.url))}
                <button class="icon-btn rerun" class:flip={ciOpen[l.name]} aria-expanded={!!ciOpen[l.name]} aria-label="Show failing output on {l.name}"
                  title={ciOpen[l.name] ? 'Hide failing output' : 'Show failing output'} onclick={() => toggleLog(l)}><Icon name="chevron-down" size={14} /></button>
              {/if}
              {#if l.pr.state === 'OPEN' && l.pr.failedChecks?.some((f) => f.rerunnable)}
                <button class="icon-btn rerun" aria-label="Rerun failed jobs on {l.name}" title="Rerun failed jobs"
                  disabled={rerunning[l.name]} onclick={() => rerun(l.name)}><Icon name="refresh" size={14} spin={rerunning[l.name]} /></button>
              {/if}
            {:else}
              <span class="muted">—</span>
            {/if}
          </div>
          <div class="tools" class:shown={checking === l.name || removeArm.armed === l.name}>
            {#if toolchain}
              <button class="icon-btn" aria-label="Run checks on {l.name}" title="Run checks" disabled={checking !== null} onclick={() => runChecks(l.name)}>
                <Icon name="play" spin={checking === l.name} />
              </button>
            {/if}
            <button class="icon-btn" aria-label="Open {l.name} in {editor}" title="Open in {editor}" onclick={() => api.openEditor(l.dir).catch(fail)}>
              <Icon name="code" />
            </button>
            <button class="icon-btn" aria-label="Show {l.name} in Finder" title="Show in Finder" onclick={() => api.openFolder(l.dir).catch(fail)}>
              <Icon name="folder" />
            </button>
            {#if removeArm.armed === l.name}
              <button class="btn small danger-text" onclick={() => removeLeg(l.name)} aria-label="Confirm removing {l.name} from this change">Remove?</button>
            {:else}
              <button class="icon-btn" aria-label="Remove {l.name} from this change" title="Remove from this change (its branch stays in the repo)" onclick={() => removeLeg(l.name)}>
                <Icon name="close" />
              </button>
            {/if}
          </div>
          {#if ciOpen[l.name] && l.pr?.state === 'OPEN'}
            <div class="ci">
              {#each (l.pr.failedChecks ?? []).filter((f) => isActionsJob(f.url)) as fc, i (fc.url)}
                {@const g = ciLogs[fc.url]}
                <div class="ci-head small">
                  <span class="warn">{fc.name}</span>
                  {#if g && 'step' in g && g.step}<span class="muted">step “{g.step}”</span>{/if}
                  <span class="grow"></span>
                  <a href={fc.url} onclick={(e) => { e.preventDefault(); api.openURL(fc.url) }}>Open job</a>
                  {#if i === 0}<button class="link small" aria-label="Hide failing output on {l.name}" onclick={() => toggleLog(l)}>Hide</button>{/if}
                </div>
                {#if !g}
                  <pre class="log ci-log muted">Loading the failed steps…</pre>
                {:else if 'error' in g}
                  <pre class="log ci-log warn">{g.error}</pre>
                {:else}
                  <pre class="log ci-log selectable">{(g.lines ?? []).join('\n') || 'GitHub has no output for the failed steps yet.'}</pre>
                  {#if g.total > (g.lines?.length ?? 0)}<span class="small muted">Last {g.lines?.length} of {g.total} lines</span>{/if}
                {/if}
              {/each}
            </div>
          {/if}
        </div>
      {/each}
    </section>

    <section class="panel">
      <div class="tabs">
        <div role="tablist" aria-label="Local checks and activity">
          {#if toolchain}
            <button role="tab" id="cv-tab-checks" aria-controls="cv-panel-checks" aria-selected={tab === 'checks'} tabindex={tab === 'checks' ? 0 : -1}
              bind:this={tabs.checks} onclick={() => (tab = 'checks')} onkeydown={tabKey}>Local checks{#if failingChecks.length}<span class="warn">{` · ${failingChecks.length} failing`}</span>{/if}</button>
          {/if}
          <button role="tab" id="cv-tab-activity" aria-controls="cv-panel-activity" aria-selected={tab === 'activity'} tabindex={tab === 'activity' ? 0 : -1}
            bind:this={tabs.activity} onclick={() => (tab = 'activity')} onkeydown={tabKey}>Activity</button>
        </div>
        {#if toolchain && checks.some((c) => c.name === 'unchanged') && checking === null}
          <button class="link small" onclick={() => runChecks('', true)} title="Run every leg's checks, unchanged ones too">Run all</button>
        {/if}
      </div>
      {#if tab === 'checks'}
        <div class="tabpanel" role="tabpanel" id="cv-panel-checks" aria-labelledby="cv-tab-checks" tabindex="0">
          {#if checks.length === 0}
            <p class="muted small">Run checks to see go, php, js and buf results for every leg here.</p>
          {:else}
            <div class="check-list">
              {#each checkLegs as leg (leg)}
                <div class="check-leg mono">{leg}</div>
                {#each checks.filter((c) => c.leg === leg) as c (c.name)}
                  <div class="check">
                    {#if c.state === 'running'}<Icon name="running" spin />
                    {:else if c.state === 'pass'}<Icon name="check" color="var(--ok)" />
                    {:else if c.state === 'fail'}<Icon name="x" color="var(--warn)" />
                    {:else}<Icon name="clock" color="var(--muted)" />{/if}
                    <span class="mono grow">{c.name}</span>
                    <span class="small muted">{c.state === 'skip' ? c.output : c.state === 'running' ? 'running' : `${(c.ms / 1000).toFixed(1)}s`}</span>
                  </div>
                  {#if c.state === 'fail' && c.output}<pre class="log selectable">{c.output}</pre>{/if}
                {/each}
              {/each}
            </div>
          {/if}
        </div>
      {:else}
        <div class="tabpanel" role="tabpanel" id="cv-panel-activity" aria-labelledby="cv-tab-activity" tabindex="0">
          {#each activityDays as day (day.label)}
            <div class="day eyebrow">{day.label}</div>
            {#each day.items as a (a.at + a.text)}
              <div class="act">
                <span class="muted mono" title={new Date(a.at).toLocaleString()}>{day.label === 'Today' ? `${ago(a.at, now)} ago` : new Date(a.at).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}</span>
                <span class={a.tone}>{a.text}</span>
              </div>
            {/each}
          {:else}
            <p class="muted small">Syncs, checks, PRs, CI and reviews for this change are kept here.</p>
          {/each}
        </div>
      {/if}
    </section>
  </div>

  {#if syncOpen}
    <SyncDialog {id} onclose={() => (syncOpen = false)} onsync={sync} />
  {/if}
  {#if impactOpen}
    <ImpactDialog {view} onclose={() => (impactOpen = false)} />
  {/if}
  {#if threadsOpen}
    <ThreadsDialog {view} onclose={() => (threadsOpen = false)} />
  {/if}
  {#if diffOpen}
    <DiffDialog {view} onclose={() => (diffOpen = false)} />
  {/if}
  {#if shareOpen}
    <ShareDialog {view} onclose={() => (shareOpen = false)} />
  {/if}
  {#if app.composer}
    <Composer {view} ticketKey={ticketKey} onclose={() => (app.composer = false)} />
  {/if}
  {#if stackOpen}
    <StackDialog {view} onclose={() => (stackOpen = false)} />
  {/if}
  {#if addOpen}
    <AddReposDialog {view} onclose={() => (addOpen = false)} onpublish={() => { addOpen = false; app.composer = true }} />
  {/if}
  {#if edgesOpen}
    <EdgesDialog {view} onclose={() => (edgesOpen = false)} />
  {/if}
  {#if cleaning}
    <CleanDialog items={cleaning} discard={discarding} onclose={closeClean} />
  {/if}
  {#if app.trainOpen}
    <TrainDialog {view} onclose={() => (app.trainOpen = false)} />
  {/if}
{/if}

<style>
  .sk { display: block; border-radius: 6px; background: var(--panel); animation: pulse 1.4s ease-in-out infinite; }
  .sk-meta { width: 40%; height: 12px; }
  .sk-title { width: 60%; height: 34px; }
  .sk-context { height: 44px; border-radius: 12px; }
  .sk-row { height: 58px; border-top: 1px solid var(--line); animation: pulse 1.4s ease-in-out infinite; }
  .sk-row:first-child { border-top: 0; }
  @keyframes pulse { 50% { opacity: 0.5; } }
  .held { color: var(--text-2); white-space: nowrap; animation: held-in 150ms var(--ease-out) 400ms both; }
  @keyframes held-in { from { opacity: 0; } }
  .train { white-space: nowrap; max-width: 260px; overflow: hidden; text-overflow: ellipsis; }
  .landed { border: 1px solid var(--ok-border); background: var(--ok-bg); border-radius: 12px; font-size: 13px; }
  .page { padding: 0 calc(32px - var(--scrollbar)) 28px 32px; display: flex; flex-direction: column; gap: 20px; min-height: 100%; }
  /* Actions drop below the title when both don't fit, rather than squeezing it. */
  header { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-end; gap: 14px 24px; padding-top: 28px; }
  .heading { display: flex; flex-direction: column; gap: 6px; min-width: min(360px, 100%); flex: 1 1 360px; }
  .meta { flex-basis: 100%; margin-bottom: -8px; display: flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; font-size: 12px; color: var(--muted); white-space: nowrap; }
  .meta .input, .leg-branch { min-height: 0; height: 22px; padding: 0 6px; border-radius: 5px; font-size: 12px; width: 24ch; }
  .accent { color: var(--accent-text); }
  h1 { margin: 0; font-family: var(--display); font-weight: 700; font-size: 30px; letter-spacing: -0.01em; line-height: 1.15; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .title-btn { all: unset; cursor: text; max-width: 100%; overflow: hidden; text-overflow: ellipsis; border-radius: 6px; }
  .title-btn:hover { box-shadow: 0 0 0 4px var(--panel); background: var(--panel); }
  .title-btn:focus-visible { outline: 2px solid var(--accent-text); outline-offset: 2px; }
  .untitled { color: var(--muted); }
  /* Same box as the h1 (line-height 1.15, no border or padding) so editing doesn't move the page; the ring is a shadow. */
  .title-input {
    display: block; box-sizing: border-box; width: 100%; height: 1.15em; margin: 0; padding: 0; border: 0; border-radius: 6px;
    font-family: var(--display); font-weight: 700; font-size: 30px; letter-spacing: -0.01em; line-height: 1.15;
    color: inherit; background: var(--nav); outline: none; box-shadow: 0 0 0 4px var(--nav), 0 0 0 5px var(--accent-text);
  }
  .actions { display: flex; gap: 8px; align-items: center; flex-shrink: 0; margin-left: auto; }
  .caret { display: inline-flex; color: var(--muted); margin-right: -4px; }
  .day { margin: 10px 0 4px; }
  .day:first-of-type { margin-top: 0; }
  .failed { overflow-wrap: anywhere; }
  .failed a { text-decoration: underline; text-decoration-color: var(--warn-border); text-underline-offset: 2px; }
  .rerun { width: 24px; height: 24px; flex-shrink: 0; }
  .rerun :global(svg) { transition: transform 160ms var(--ease-out); }
  .rerun.flip :global(svg) { transform: rotate(180deg); }
  .ci { grid-column: 1 / -1; display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .ci-head { display: flex; gap: 10px; align-items: baseline; margin-top: 4px; }
  .log.ci-log { margin: 0; max-height: 320px; }
  .ticket-id, .branch-btn { display: inline-flex; align-items: center; gap: 4px; }
  .link { border: 0; background: none; padding: 0; color: var(--accent-text); font: inherit; cursor: pointer; }
  .link:hover:not(:disabled) { color: var(--link-hover); text-decoration: underline; }
  .link:disabled { color: var(--muted); cursor: default; }
  .link.quiet { color: inherit; }
  .link.warn { color: var(--warn-text); }
  .grow-text { flex: 1; min-width: 0; line-height: 1.45; }
  .off-list { margin: 4px 0 0; padding: 0; list-style: none; }
  .clip { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

  .context {
    display: flex; flex-wrap: wrap; align-items: center; gap: 10px 20px; padding: 10px 16px; border-radius: 12px;
    background: var(--panel); border: 1px solid var(--line); font-size: 13px;
  }
  .seg { display: flex; align-items: center; gap: 8px; min-width: 0; flex-shrink: 0; }
  /* Every seg has a divider; shifting the row left and clipping hides it on whichever seg starts a line. */
  .segs {
    flex: 0 0 calc(100% + 21px); display: flex; flex-wrap: wrap; align-items: center; gap: 10px 20px; min-width: 0;
    margin-left: -21px; clip-path: inset(-12px -12px -12px 12px);
  }
  .seg { padding-left: 20px; border-left: 1px solid var(--line-2); }
  .seg > .eyebrow { margin-right: 2px; flex-shrink: 0; }
  .stack-name { max-width: 28ch; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; }
  .stack-name-input { min-height: 0; height: 26px; padding: 0 8px; border-radius: 6px; font-size: 13px; width: 28ch; }
  .ticket-seg { flex: 1 1 auto; }
  .ticket-seg.editing { flex: 1 1 420px; }
  .nowrap, .disclosure { white-space: nowrap; flex-shrink: 0; }
  .disclosure { display: inline-flex; align-items: center; gap: 3px; }
  .disclosure:hover:not(:disabled) { text-decoration: none; }
  .disclosure :global(.icon) { transition: rotate 160ms var(--ease-out); }
  .disclosure[aria-expanded='true'] :global(.icon) { rotate: 180deg; }
  .ticket-title { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text); }
  .ticket-input { flex: 1; min-height: 30px; }
  .order-seg { flex: 1 1 auto; font-size: 12px; }
  .order-names { display: flex; flex-wrap: wrap; gap: 2px 8px; min-width: 0; }
  .context-tools { display: flex; align-items: center; gap: 14px; margin-left: auto; flex-shrink: 0; }
  /* Lets a wide description table scroll instead of stretching the row. */
  /* Block, not flex: WebKit leaves a code block's sideways scrollbar out of a flex item's height, so it covers what follows. */
  .ticket-details { flex-basis: 100%; min-width: 0; padding: 12px 4px 6px 0; border-top: 1px solid var(--line); }
  .ticket-details > * + * { margin-top: 14px; }
  .ticket-details dl { display: flex; flex-wrap: wrap; gap: 10px 32px; margin: 0; }
  .ticket-details dt { margin-bottom: 3px; }
  .ticket-details dd { margin: 0; color: var(--text); }
  .ticket-desc { line-height: 1.55; color: var(--text-2); }
  .ticket-details p { margin-bottom: 0; }

  .tray { border: 1px solid var(--warn-border); background: var(--warn-row); border-radius: 12px; overflow: hidden; font-size: 13px; }
  .tray-head { display: flex; align-items: center; gap: 10px; padding: 9px 16px; font-weight: 500; border-bottom: 1px solid var(--warn-border); }
  .tray-dot { width: 8px; height: 8px; border-radius: 50%; background: var(--warn); }
  .item { display: flex; align-items: center; gap: 12px; padding: 8px 12px 8px 16px; }
  .item + .item { border-top: 1px solid var(--line); }
  .item > :global(svg) { flex-shrink: 0; }

  .head-tools { display: flex; justify-content: flex-end; }
  .head-tools .add { text-transform: none; letter-spacing: normal; font-family: var(--sans); }
  .danger-text { color: var(--warn-text); border-color: var(--warn-border); }

  .legs { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
  .row {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(0, 2.2fr) minmax(0, 0.7fr) minmax(0, 1.9fr) 136px;
    gap: 14px; padding: 13px 16px; align-items: center; border-top: 1px solid var(--line);
  }
  .row.head { border-top: 0; background: var(--panel); padding: 10px 16px; }
  .row.warnrow { box-shadow: inset 3px 0 0 var(--warn); }
  .stack { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
  .stack > * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .strong { font-size: 13.5px; }
  .small { font-size: 12px; }
  .cell { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; background: var(--muted); }
  .dot.ok { background: var(--ok); }
  .dot.warn { background: var(--warn); }
  .tools { display: flex; justify-content: flex-end; gap: 2px; opacity: 0; transition: opacity 120ms ease-out; }
  .row:hover .tools, .row:focus-within .tools, .tools.shown { opacity: 1; }
  @media (hover: none) { .tools { opacity: 1; } }
  .tools :global(.icon-btn:disabled) { opacity: 0.4; }

  /* The panel takes the window's leftover height and scrolls inside it. */
  .panel { flex: 1 0 auto; min-height: 320px; display: flex; flex-direction: column; border-radius: 12px; border: 1px solid var(--line); background: var(--panel); overflow: hidden; }
  .tabs { display: flex; align-items: center; gap: 12px; padding: 8px 16px 8px 10px; border-bottom: 1px solid var(--line); }
  .tabs [role='tablist'] { display: flex; gap: 4px; margin-right: auto; }
  [role='tab'] { min-height: 30px; padding: 0 12px; border: 0; border-radius: 7px; background: transparent; color: var(--muted); font-size: 13px; cursor: pointer; }
  [role='tab'][aria-selected='true'] { background: var(--hover); color: var(--text); }
  @media (hover: hover) and (pointer: fine) {
    [role='tab'][aria-selected='false']:hover { color: var(--text); }
  }
  .tabpanel { flex: 1; padding: 14px 18px; display: flex; flex-direction: column; gap: 10px; }
  .tabpanel > * { flex-shrink: 0; }
  .branch-line { display: flex; gap: 0.5ch; min-width: 0; }
  .branch-line > .link { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .branch-line > .base { flex-shrink: 0; }
  .tabpanel p { margin: 0; }
  .check-list { display: flex; flex-direction: column; gap: 6px; }
  .check-leg { font-size: 12px; color: var(--muted); margin-top: 6px; }
  .check-leg:first-child { margin-top: 0; }
  .check { display: flex; align-items: center; gap: 10px; font-size: 13px; }
  .grow { flex: 1; min-width: 0; }
  .log {
    margin: 2px 0 6px 26px; padding: 10px 12px; background: var(--log-bg); border: 1px solid var(--line);
    border-radius: 8px; font: 12px/1.6 var(--mono); color: var(--text-2); white-space: pre-wrap; max-height: 260px; overflow: auto;
  }
  .act { display: grid; grid-template-columns: 64px minmax(0, 1fr); gap: 8px; font-size: 13px; line-height: 1.45; }
  .act > :last-child { overflow-wrap: anywhere; }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .landed { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .log { border: 2px solid var(--line); }
</style>
