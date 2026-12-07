<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { api } from '@lib/api'
  import { ago, reviewLabel, slackMessage } from '@lib/format'
  import { app, checkOut, fail, loadCleanPlan, loadHistory, log, navigate, switching as switchingIds } from '@lib/state.svelte'
  import { editorLabel, keycaps, shortcutFor } from '@lib/settings.svelte'
  import type { CleanItem, JiraTicket, LegView } from '@lib/types'
  import Description from './Description.svelte'
  import ShareDialog from './ShareDialog.svelte'
  import SyncDialog from './SyncDialog.svelte'
  import Composer from './Composer.svelte'
  import CopySlack from './CopySlack.svelte'
  import TrainDialog from './TrainDialog.svelte'
  import AddReposDialog from './AddReposDialog.svelte'
  import StackDialog from './StackDialog.svelte'
  import EdgesDialog from './EdgesDialog.svelte'
  import CleanDialog from './CleanDialog.svelte'
  import Icon from './Icon.svelte'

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

  const landed = $derived(!!view?.remote && view.legs.length > 0 && view.legs.every((l) => l.pr && l.pr.state !== 'OPEN'))
  const cleanItem = $derived((app.cleanPlan ?? []).find((c) => c.id === id))
  // Held apart from the plan, which drops the change as soon as it's cleaned.
  let cleaning = $state<CleanItem | null>(null)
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
      cleaning = await api.discardPlan(id)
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
  const onTop = $derived(!stack.length || stack[stack.length - 1].id === id)
  let edgesOpen = $state(false)
  let confirmRemove = $state('')

  async function removeLeg(name: string) {
    if (confirmRemove !== name) {
      confirmRemove = name
      setTimeout(() => { if (confirmRemove === name) confirmRemove = '' }, 4000)
      return
    }
    confirmRemove = ''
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
  let checking = $state<string | null>(null)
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
    if (!view || app.composer || app.trainOpen || shareOpen || syncOpen) return
    switch (command) {
      case 'shareTester':
        shareOpen = true
        break
      case 'syncAll':
        if (!syncing) syncOpen = true
        break
      case 'runChecks':
        if (checking === null) runChecks()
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
  let undoLegs = $state<string[]>([])
  let undoing = $state(false)
  const loadUndo = () => api.canUndoSync(id).then((l) => (undoLegs = l))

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

  // Publishing ends the window in which a sync can be undone.
  $effect(() => {
    if (!app.composer) loadUndo()
  })

  // Activity entries grouped under a heading per day.
  const activityDays = $derived.by(() => {
    const days: { label: string; items: typeof activity }[] = []
    const today = new Date().toDateString()
    const yesterday = new Date(Date.now() - 86_400_000).toDateString()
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
    if (l.ahead) lines.push(`↑${l.ahead}: ${l.ahead === 1 ? 'a commit' : `${l.ahead} commits`} on ${view?.branch} not yet on ${l.base}`)
    if (l.behind) lines.push(`↓${l.behind}: ${l.base} has ${l.behind === 1 ? 'a commit' : `${l.behind} commits`} this branch doesn't; Sync all rebases onto it`)
    if (l.dirty) lines.push(`${l.dirty} uncommitted: files changed but not committed, which Publish PRs leaves out`)
    if (!l.onBranch) lines.push(`The repo has ${l.current || 'a detached HEAD'} checked out, not ${view?.branch}`)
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
    checking = leg || '*'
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
      checking = null
    }
  }

  function prState(l: LegView) {
    const pr = l.pr
    if (!pr) return null
    if (pr.state !== 'OPEN') return { icon: 'check' as const, color: 'var(--muted)', text: pr.state.toLowerCase() }
    const total = pr.pass + pr.fail + pr.pending
    if (total === 0) return { icon: 'clock' as const, color: 'var(--muted)', text: 'No checks' }
    if (pr.fail > 0) return { icon: 'x' as const, color: 'var(--warn)', text: (pr.failing ?? []).join(', ') || `${pr.fail} failing` }
    if (pr.pending > 0) return { icon: 'running' as const, color: 'var(--muted)', text: `${pr.pending} of ${total} running` }
    return { icon: 'check' as const, color: 'var(--ok)', text: `${pr.pass}/${total} passing` }
  }

  let rerunning = $state<Record<string, boolean>>({})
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

  function reviewIcon(review: string) {
    if (review === 'APPROVED') return { icon: 'check' as const, color: 'var(--ok)' }
    if (review === 'CHANGES_REQUESTED') return { icon: 'alert' as const, color: 'var(--warn)' }
    return { icon: 'clock' as const, color: 'var(--muted)' }
  }
</script>

{#if !view}
  <div class="loading muted">Loading {id}…</div>
{:else}
  <div class="page">
    <header style="--wails-draggable: drag">
      <div class="heading">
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
              title="Branch: click to point this change at another; one that doesn't exist yet is renamed from {view.branch}"><Icon name="branch" size={11} />{view.branch}</button><span>·</span>
          {/if}
          <span title="Local git state is watched every few seconds; GitHub is read every minute">
            {view.remote ? `GitHub ${ago(view.remoteAt, now)} ago` : 'GitHub not read yet'}
          </span>
          <span>·</span>
          <span class={trainState.tone} title={trainState.full}>merge train: {trainState.short}</span>
          {#if view.worktrees}
            <span>·</span>
            <span title="Each repo has its own worktree under the change, so the clones stay on their branches">worktrees</span>
          {:else if view.legs.length}
            <span>·</span>
            {#if offBranch.length === 0}
              <span class="ok">checked out</span>
              <span>·</span>
              <button class="link" disabled={switching} onclick={() => switchTo(true)} style="--wails-draggable: no-drag"
                title="Switch every repo to {view.legs[0].base}">{switching ? 'switching…' : `→ ${view.legs[0].base}`}</button>
            {:else}
              <span class="warn">not checked out</span>
              <span>·</span>
              <button class="link" disabled={switching} onclick={() => switchTo(false)} style="--wails-draggable: no-drag"
                title="Check out {view.branch} in every repo (⌘⇧O)">{switching ? 'switching…' : 'check out'}</button>
            {/if}
          {/if}
        </div>
        {#if titleDraft !== null}
          <input class="title-input" bind:value={titleDraft} use:selectAll onkeydown={titleKey} onblur={saveTitle}
            placeholder="Untitled change" aria-label="Change title" style="--wails-draggable: no-drag" />
        {:else}
          <h1><button class="title-btn" class:untitled={!view.title} onclick={editTitle} title="Rename" style="--wails-draggable: no-drag">{view.title || 'Untitled change'}</button></h1>
        {/if}
      </div>
      <div class="actions" style="--wails-draggable: no-drag">
        <button class="icon-btn" aria-label="Delete this change" title="Delete change" disabled={planningDiscard} onclick={planDiscard}>
          <Icon name="trash" spin={planningDiscard} />
        </button>
        {#if onTop && view.legs.length}
          <button class="icon-btn" aria-label="Stack a part on this change" title="Stack a part: the next PRs for this ticket, on top of {view.branch}" onclick={() => (stackOpen = true)}>
            <Icon name="stack" />
          </button>
        {/if}
        <button class="icon-btn" aria-label="Share with a tester" title="Share with a tester ({keycaps(shortcutFor('shareTester')).join('')})" onclick={() => (shareOpen = true)}>
          <Icon name="link" />
        </button>
        <button class="icon-btn" aria-label="Refresh from GitHub" title="Refresh (⌘R)" disabled={refreshing} onclick={refresh}>
          <Icon name={refreshing ? 'running' : 'refresh'} spin={refreshing} />
        </button>
        {#if undoLegs.length && !syncing}
          <button class="link small undo" disabled={undoing} onclick={undoSync}
            title="Put {undoLegs.join(', ')} back on the commits they had before the last sync">{undoing ? 'Undoing…' : 'Undo sync'}</button>
        {/if}
        <button class="btn" onclick={() => (syncOpen = true)} disabled={syncing} title="Preview, then rebase each clean leg onto its base">
          <Icon name="sync" spin={syncing} />Sync all
        </button>
        <button class="btn" onclick={() => runChecks()} disabled={checking !== null} title="Runs checks in legs changed since their checks last passed">
          <Icon name="play" spin={checking === '*'} />Run checks
        </button>
        <span class="tip" title={trainState.full}>
          <button class="btn" onclick={() => (app.trainOpen = true)} disabled={!view.legs.some((l) => l.pr)}>
            <Icon name="branch" spin={trainRunning} />{trainRunning ? 'Train running' : 'Merge train'}
          </button>
        </span>
        {#if unpublished}
          <button class="btn primary" onclick={() => (app.composer = true)}>
            <Icon name="send" />{view.legs.some((l) => !l.pr) ? 'Open PRs' : 'Publish PRs'}
          </button>
        {:else}
          <button class="btn" onclick={() => (app.composer = true)} title="Push branches and update PR descriptions">
            <Icon name="send" />Update PRs
          </button>
        {/if}
        {#if slackText}<CopySlack text={slackText} />{/if}
      </div>
    </header>

    {#if stack.length}
      <nav class="stack-strip" aria-label="Stack">
        <span class="eyebrow">Stack</span>
        <ol class="parts">
          {#each stack as p, i (p.id)}
            <li>
              <button class="part" class:current={p.id === id} aria-current={p.id === id ? 'page' : undefined}
                onclick={() => p.id !== id && navigate({ name: 'change', id: p.id })} title="{p.branch}{p.title ? ` · ${p.title}` : ''}">
                <span class="num mono">{i + 1}</span><span class="name">{p.title || p.branch}</span>
              </button>
            </li>
          {/each}
        </ol>
        {#if onTop}
          <button class="btn small next-part" onclick={() => (stackOpen = true)}><Icon name="plus" size={13} />Next part</button>
        {/if}
      </nav>
    {/if}

    {#if view.ticket || ticketDraft !== null}
      <div class="ticket-strip">
        <span class="eyebrow">Ticket</span>
        {#if ticketDraft !== null}
          <input class="input mono ticket-input" bind:value={ticketDraft} use:selectAll onkeydown={ticketKeydown}
            placeholder="Jira key or link; leave empty to unlink" aria-label="Jira ticket" />
          <button class="btn small" onclick={() => (ticketDraft = null)}>Cancel</button>
          <button class="btn small primary" onclick={saveTicket}>Save</button>
        {:else}
          <button class="link mono" onclick={() => api.openURL(view.ticket)}>{view.ticket.replace('https://', '')}</button>
          <span class="muted grow-text">{jira?.error ? jira.error : jira?.summary || 'Shown in every PR’s description.'}</span>
          {#if jira && !jira.error}
            <button class="btn small" aria-expanded={ticketOpen} onclick={() => (ticketOpen = !ticketOpen)}>{ticketOpen ? 'Hide details' : 'Details'}</button>
          {/if}
          <button class="btn small" onclick={() => (ticketDraft = view.ticket)}>Change link</button>
        {/if}
        {#if ticketOpen && jira && !jira.error && ticketDraft === null}
          <div class="ticket-details">
            <dl>
              {#each jiraFacts as [label, value] (label)}<div><dt class="eyebrow">{label}</dt><dd>{value}</dd></div>{/each}
            </dl>
            {#if jira.description}
              <div class="ticket-desc selectable"><Description text={jira.description} /></div>
            {:else}
              <p class="muted small">No description.</p>
            {/if}
          </div>
        {/if}
      </div>
    {/if}

    {#if landed}
      <div class="landed-banner">
        <Icon name="check" color="var(--ok)" />
        <span class="grow-text">
          {#if cleanItem?.ready}
            Every PR has landed. Clean up deletes this change's branches{cleanItem.switches.length ? ', switches repos back to their base' : ''} and removes it from My changes.
          {:else if cleanItem}
            Every PR has landed, but it can't be cleaned up yet: <span class="warn">{cleanItem.reason}</span>
          {:else}
            Every PR has landed. Checking what cleaning up would remove…
          {/if}
        </span>
        {#if cleanItem?.ready}
          <button class="btn small" onclick={() => (cleaning = cleanItem ?? null)}><Icon name="close" size={14} />Clean up</button>
        {:else}
          <button class="btn small" disabled={app.cleanLoading} onclick={loadCleanPlan}><Icon name="refresh" size={14} spin={app.cleanLoading} />Recheck</button>
        {/if}
      </div>
    {/if}

    {#if offBranch.length > 0}
      <div class="switch-banner">
        <Icon name="branch" />
        <span class="grow-text">
          {offBranch.length} of {view.legs.length} repos aren't on <span class="mono">{view.branch}</span>, so local services there run other code:
          <span class="mono">{offBranch.map((l) => `${l.name} (${l.current || 'detached'})`).join(', ')}</span>
        </span>
        <button class="btn small" disabled={switching} onclick={() => switchTo(false)}>
          <Icon name="sync" size={14} spin={switching} />Switch to {view.branch}
        </button>
      </div>
    {/if}

    {#if pinLegs.length > 0}
      <div class="pin-banner">
        <Icon name="sync" />
        <div class="grow-text pin-text">
          {#each pinsByUpstream as u (u.upstream)}
            <div><span class="mono">{u.upstream}</span> merged: pin it at <span class="mono">{u.rev.slice(0, 7)}</span> in <span class="mono">{u.legs.join(', ')}</span></div>
          {/each}
          {#each pinProblems as text (text)}
            <div class="small warn selectable">{text}</div>
          {/each}
        </div>
        <button class="btn small primary" disabled={committingPins} onclick={commitPins}>
          <Icon name="send" size={14} spin={committingPins} />Commit & push
        </button>
      </div>
    {/if}

    {#if view.graphError}
      <div class="banner warn">{view.graphError}</div>
    {/if}

    <section class="order" aria-label="Merge order">
      <div class="eyebrow order-label" title="Repos merge left to right: each one waits for those it depends on. Repos stacked together can merge in any order.">Merge order</div>
      {#each levels as legs, i}
        {#if i > 0}<div class="arrow muted">→</div>{/if}
        <div class="level">
          {#each legs as l (l.repo)}
            <div class="chip mono {tone(l)}" title={chipTitle(l)}>{l.name}</div>
          {/each}
        </div>
      {/each}
      <button class="btn small repin" onclick={() => (edgesOpen = true)} title="See why each repo is where it is, and declare or remove dependencies">
        <Icon name="branch" size={14} />Edit order
      </button>
      {#if goEdges > 0}
        <button class="btn small" onclick={pin} disabled={pinning} title="Point downstream Go legs at their upstream leg's merge commit (or pushed commit before it merges), then commit and push go.mod/go.sum">
          <Icon name="sync" size={14} spin={pinning} />Re-pin
        </button>
      {/if}
      <div class="order-note muted">
        {#if view.edges.length === 0}
          No dependencies found: legs can merge in any order
        {:else}
          {view.edges.filter((e) => e.via).length} inferred from manifests{#if view.edges.some((e) => !e.via)}, {view.edges.filter((e) => !e.via).length} declared{/if}
        {/if}
      </div>
    </section>

    <section class="legs" aria-label="Legs">
      <div class="row head eyebrow">
        <div title="Each repo in the change is a leg">Leg</div>
        <div title="The change's branch into the repo's base, and what's local: ↑ commits to push, ↓ commits to sync, uncommitted files">Branch · local</div>
        <div title="The repo's pull request on GitHub">PR</div>
        <div title="CI on the PR, from GitHub">Checks</div>
        <div title="The PR's review decision on GitHub">Review</div>
        <div class="head-tools"><button class="btn small add" onclick={() => (addOpen = true)}><Icon name="plus" size={14} />Add repos</button></div>
      </div>
      {#each view.legs as l (l.repo)}
        {@const local = localText(l)}
        {@const ci = prState(l)}
        {@const editor = editorLabel(l.lang)}
        <div class="row" class:warnrow={tone(l) === 'warn'}>
          <div class="stack">
            <span class="mono strong">{l.repo}</span>
            {#if l.blockers.length}<span class="small warn" title="What has to change before the merge train can merge this PR">{l.blockers.join(' · ')}</span>{:else if view.remote && l.pr}<span class="small ok" title="Nothing stops the merge train merging this PR">ready</span>{/if}
          </div>
          <div class="stack">
            <span class="mono">{view.branch} → {l.base}</span>
            <span class="small" class:warn={local.warn} class:muted={!local.warn} title={localTitle(l)}>{local.text}</span>
          </div>
          <div class="stack">
            {#if l.pr}
              <a href={l.pr.url} class="mono" onclick={(e) => { e.preventDefault(); api.openURL(l.pr!.url) }}>#{l.pr.number}</a>
              {#if l.pr.draft}<span class="small muted">draft</span>{/if}
            {:else if l.prError}
              <span class="small warn" title={l.prError}>GitHub error</span>
            {:else}
              <span class="muted">{view.remote ? 'not opened' : '—'}</span>
            {/if}
          </div>
          <div class="cell">
            {#if ci && l.pr?.failedChecks?.length && l.pr.state === 'OPEN'}
              <Icon name="x" color="var(--warn)" />
              <span class="failed">
                {#each l.pr.failedChecks as fc, i (i)}
                  {#if i}<span class="warn">{', '}</span>{/if}{#if fc.url.startsWith('https://')}<a href={fc.url} class="warn" title="Open the failing job"
                    onclick={(e) => { e.preventDefault(); api.openURL(fc.url) }}>{fc.name}</a>{:else}<span class="warn">{fc.name}</span>{/if}
                {/each}
              </span>
              {#if l.pr.failedChecks.some((f) => f.rerunnable)}
                <button class="icon-btn rerun" aria-label="Rerun failed jobs on {l.name}" title="Rerun failed jobs"
                  disabled={rerunning[l.name]} onclick={() => rerun(l.name)}><Icon name="refresh" size={14} spin={rerunning[l.name]} /></button>
              {/if}
            {:else if ci}<Icon name={ci.icon} color={ci.color} /><span class:warn={ci.icon === 'x'}>{ci.text}</span>{:else}<span class="muted">—</span>{/if}
          </div>
          <div class="cell">
            {#if l.pr && l.pr.state === 'OPEN'}
              {@const r = reviewIcon(l.pr.review)}
              <Icon name={r.icon} color={r.color} /><span class:warn={l.pr.review === 'CHANGES_REQUESTED'}>{reviewLabel(l.pr.review)}</span>
            {:else}
              <span class="muted">—</span>
            {/if}
          </div>
          <div class="tools">
            <button class="icon-btn" aria-label="Run checks on {l.name}" title="Run checks" disabled={checking !== null} onclick={() => runChecks(l.name)}>
              <Icon name="play" spin={checking === l.name} />
            </button>
            <button class="icon-btn" aria-label="Open {l.name} in {editor}" title="Open in {editor}" onclick={() => api.openEditor(l.dir).catch(fail)}>
              <Icon name="code" />
            </button>
            <button class="icon-btn" aria-label="Show {l.name} in Finder" title="Show in Finder" onclick={() => api.openFolder(l.dir).catch(fail)}>
              <Icon name="folder" />
            </button>
            {#if confirmRemove === l.name}
              <button class="btn small danger-text" onclick={() => removeLeg(l.name)} aria-label="Confirm removing {l.name} from this change">Remove?</button>
            {:else}
              <button class="icon-btn" aria-label="Remove {l.name} from this change" title="Remove from this change (its branch stays in the repo)" onclick={() => removeLeg(l.name)}>
                <Icon name="close" />
              </button>
            {/if}
          </div>
        </div>
      {/each}
    </section>

    <div class="panels">
      <section class="panel output" aria-label="Local checks">
        <div class="panel-head">
          <div class="panel-title">Local checks</div>
          {#if failingChecks.length}<span class="small warn">{failingChecks.length} failing</span>{/if}
          {#if checks.some((c) => c.name === 'unchanged') && checking === null}
            <button class="link small" onclick={() => runChecks('', true)} title="Run every leg's checks, unchanged ones too">Run all</button>
          {/if}
        </div>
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
      </section>
      <section class="panel activity" aria-label="Activity">
        <div class="panel-head"><div class="panel-title">Activity</div></div>
        {#each activityDays as day (day.label)}
          <div class="day eyebrow">{day.label}</div>
          {#each day.items as a (a.at + a.text)}
            <div class="act">
              <span class="muted mono" title={new Date(a.at).toLocaleString()}>{day.label === 'Today' ? ago(a.at, now) : new Date(a.at).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}</span>
              <span class={a.tone}>{a.text}</span>
            </div>
          {/each}
        {:else}
          <p class="muted small">Syncs, checks, PRs, CI and reviews for this change are kept here.</p>
        {/each}
      </section>
    </div>
  </div>

  {#if syncOpen}
    <SyncDialog {id} onclose={() => (syncOpen = false)} onsync={sync} />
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
    <CleanDialog items={[cleaning]} discard={discarding} onclose={closeClean} />
  {/if}
  {#if app.trainOpen}
    <TrainDialog {view} onclose={() => (app.trainOpen = false)} />
  {/if}
{/if}

<style>
  .loading { padding: 80px 40px; }
  .page { padding: 0 32px 28px; display: flex; flex-direction: column; gap: 20px; min-height: 100%; }
  /* Actions drop below the title when both don't fit, rather than squeezing it. */
  header { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-end; gap: 14px 24px; padding-top: 28px; }
  .heading { display: flex; flex-direction: column; gap: 6px; min-width: min(360px, 100%); flex: 1 1 360px; }
  .meta { display: flex; flex-wrap: wrap; gap: 2px 8px; font-size: 12px; color: var(--muted); white-space: nowrap; }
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
  .tip { display: inline-flex; }
  .undo { margin-right: 4px; }
  .day { margin: 10px 0 4px; }
  .day:first-of-type { margin-top: 0; }
  .failed { min-width: 0; overflow-wrap: anywhere; }
  .failed a { text-decoration: underline; text-decoration-color: var(--warn-border); text-underline-offset: 2px; }
  .rerun { width: 24px; height: 24px; flex-shrink: 0; }
  .ticket-id, .branch-btn { display: inline-flex; align-items: center; gap: 4px; }
  .stack-strip {
    display: flex; align-items: center; gap: 12px; padding: 6px 8px 6px 16px; border-radius: 12px;
    background: var(--panel); border: 1px solid var(--line); font-size: 13px;
  }
  .stack-strip .parts { flex: 1; min-width: 0; display: flex; gap: 8px; list-style: none; margin: 0; padding: 0; }
  .stack-strip li { flex: 0 1 auto; min-width: 0; display: flex; }
  .stack-strip .part {
    display: flex; align-items: center; gap: 8px; max-width: 260px; min-width: 0; padding: 4px 10px 4px 4px;
    border: 1px solid transparent; border-radius: 999px; background: none; color: var(--text-2); cursor: pointer;
    transition: transform 160ms var(--ease-out);
  }
  .stack-strip .part:active:not(.current) { transform: scale(0.97); }
  @media (hover: hover) and (pointer: fine) {
    .stack-strip .part:not(.current):hover { background: var(--hover); color: var(--text); }
  }
  .stack-strip .part.current { background: var(--accent-bg); border-color: var(--accent); color: var(--text); cursor: default; }
  .stack-strip .num {
    flex-shrink: 0; width: 20px; height: 20px; display: grid; place-items: center; border-radius: 50%;
    font-size: 11px; background: var(--raised); border: 1px solid var(--line-2);
  }
  .stack-strip .current .num { background: var(--accent); border-color: var(--accent); color: var(--on-accent); }
  .stack-strip .name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .stack-strip .next-part { flex-shrink: 0; min-height: 26px; }
  .ticket-strip {
    display: flex; flex-wrap: wrap; align-items: center; gap: 10px 14px; padding: 10px 12px 10px 16px; border-radius: 12px;
    background: var(--panel); border: 1px solid var(--line); font-size: 13px;
  }
  .ticket-strip > .grow-text { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* Lets a wide description table scroll instead of stretching the strip. */
  .ticket-details { flex-basis: 100%; min-width: 0; display: flex; flex-direction: column; gap: 14px; padding: 12px 4px 6px 0; border-top: 1px solid var(--line); }
  .ticket-details dl { display: flex; flex-wrap: wrap; gap: 10px 32px; margin: 0; }
  .ticket-details dt { margin-bottom: 3px; }
  .ticket-details dd { margin: 0; color: var(--text); }
  .ticket-desc { line-height: 1.55; color: var(--text-2); max-height: 320px; overflow: auto; }
  .ticket-input { flex: 1; min-height: 30px; }
  .switch-banner {
    display: flex; align-items: center; gap: 12px; padding: 10px 12px 10px 14px; border-radius: 10px;
    background: var(--warn-row); border: 1px solid var(--warn-border); color: var(--warn-text); font-size: 13px;
  }
  .grow-text { flex: 1; line-height: 1.45; }
  .landed-banner {
    display: flex; align-items: center; gap: 12px; padding: 10px 12px 10px 14px; border-radius: 10px;
    background: var(--ok-bg); border: 1px solid var(--ok-border); font-size: 13px;
  }
  .pin-banner {
    display: flex; align-items: center; gap: 12px; padding: 10px 12px 10px 14px; border-radius: 10px;
    background: var(--ok-bg); border: 1px solid var(--ok-border); font-size: 13px;
  }
  .pin-text { min-width: 0; }
  .banner { padding: 10px 14px; border-radius: 10px; background: var(--warn-bg); border: 1px solid var(--warn-border); font-size: 13px; }

  .order {
    display: flex; align-items: center; gap: 12px; padding: 14px 18px;
    background: var(--panel); border: 1px solid var(--line); border-radius: 12px; flex-wrap: wrap;
  }
  .order-label { width: 92px; }
  .level { display: flex; flex-direction: column; gap: 6px; }
  .chip { padding: 6px 11px; border: 1px solid var(--line-2); border-radius: 8px; font-size: 13px; }
  .chip.ok { border-color: var(--ok-border); background: var(--ok-bg); }
  .chip.warn { border-color: var(--warn-border); background: var(--warn-bg); }
  .order-note { margin-left: auto; font-size: 12px; text-align: right; }
  .repin { margin-left: 8px; }
  .head-tools { display: flex; justify-content: flex-end; }
  .link { border: 0; background: none; padding: 0; color: var(--accent-text); font: inherit; cursor: pointer; }
  .link:hover:not(:disabled) { color: var(--link-hover); text-decoration: underline; }
  .link:disabled { color: var(--muted); cursor: default; }
  .head-tools .add { text-transform: none; letter-spacing: normal; font-family: var(--sans); }
  .danger-text { color: var(--warn-text); border-color: var(--warn-border); }

  .legs { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1.8fr) minmax(0, 2.4fr) minmax(0, 0.7fr) minmax(0, 1.2fr) minmax(0, 1.1fr) 136px;
    gap: 14px; padding: 13px 16px; align-items: center; border-top: 1px solid var(--line);
  }
  .row.head { border-top: 0; background: var(--panel); padding: 10px 16px; }
  .row.warnrow { background: var(--warn-row); }
  .stack { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
  .stack > * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .strong { font-size: 13.5px; }
  .small { font-size: 12px; }
  .cell { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .cell span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tools { display: flex; justify-content: flex-end; gap: 2px; }
  .tools :global(.icon-btn:disabled) { opacity: 0.4; }

  /* The panels take the window's leftover height and scroll inside it. */
  .panels { display: grid; grid-template-columns: minmax(0, 1fr) 360px; grid-template-rows: minmax(0, 1fr); gap: 16px; flex: 1 1 0; min-height: 320px; }
  .panel { padding: 16px 18px; border-radius: 12px; border: 1px solid var(--line); display: flex; flex-direction: column; gap: 10px; overflow: auto; }
  .panel > * { flex-shrink: 0; }
  .output { background: var(--nav); }
  .activity { background: var(--panel); }
  .panel-head { display: flex; align-items: center; gap: 12px; }
  .panel-head > :first-child { margin-right: auto; }
  .panel-title { font-weight: 600; }
  .panel p { margin: 0; }
  .check-list { display: flex; flex-direction: column; gap: 6px; }
  .check-leg { font-size: 12px; color: var(--muted); margin-top: 6px; }
  .check-leg:first-child { margin-top: 0; }
  .check { display: flex; align-items: center; gap: 10px; font-size: 13px; }
  .grow { flex: 1; min-width: 0; }
  .log {
    margin: 2px 0 6px 26px; padding: 10px 12px; background: var(--log-bg); border: 1px solid var(--line);
    border-radius: 8px; font: 12px/1.6 var(--mono); color: var(--text-2); white-space: pre-wrap; max-height: 260px; overflow: auto;
  }
  .act { display: grid; grid-template-columns: 44px minmax(0, 1fr); gap: 8px; font-size: 13px; line-height: 1.45; }
  .act > :last-child { overflow-wrap: anywhere; }
</style>
