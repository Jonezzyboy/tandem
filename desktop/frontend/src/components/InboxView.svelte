<script lang="ts">
  import { onDestroy } from 'svelte'
  import { api } from '@lib/api'
  import { ago } from '@lib/format'
  import { app, fail, loadCleanPlan, loadInbox, navigate } from '@lib/state.svelte'
  import type { InboxItem } from '@lib/types'
  import CleanDialog from './CleanDialog.svelte'
  import Icon from './Icon.svelte'

  // Drafts rarely need a review yet, so they go last.
  const review = $derived([...(app.inbox?.review ?? [])].sort((a, b) => Number(a.draft) - Number(b.draft)))
  // PRs that belong to a change are reached through the change, listed above.
  const others = $derived((app.inbox?.mine ?? []).filter((it) => !it.changeId))
  const needAction = $derived(app.changes.filter((c) => c.remote && c.blocked > 0))
  const ready = $derived(app.changes.filter((c) => c.remote && !c.merged && c.blocked === 0 && c.legs > 0))

  const cleanable = $derived((app.cleanPlan ?? []).filter((c) => c.ready))
  let cleaning = $state(false)

  let now = $state(Date.now())
  const clock = setInterval(() => (now = Date.now()), 30_000)
  onDestroy(() => clearInterval(clock))

  function refresh() {
    loadInbox(true)
    loadCleanPlan()
  }
</script>

<div class="page inbox">
  <header style="--wails-draggable: drag">
    <div>
      <div class="muted mono small sub-head">{review.length ? 'Least recently updated reviews first' : ''}</div>
      <h1>Inbox</h1>
    </div>
    <div class="head-end" style="--wails-draggable: no-drag">
      {#if app.inbox?.fetchedAt}<span class="muted small">updated {ago(app.inbox.fetchedAt, now)} ago</span>{/if}
      <button class="btn" onclick={refresh} disabled={app.inboxLoading}>
        <Icon name="refresh" spin={app.inboxLoading} />Refresh
      </button>
    </div>
  </header>
  <div class="scroll">

  {#if !app.changes.length}
    <section class="welcome">
      <h2>Start your first change</h2>
      <p class="muted">A change is one piece of work across several repos: one branch in each, PRs opened and linked together, and merges in dependency order.</p>
      <ol class="muted">
        <li>Give it an ID, usually the ticket, which also names the branch.</li>
        <li>Pick the repos it touches. Each gets the branch from a fresh <span class="mono">main</span>.</li>
        <li>Commit as usual, then open every PR at once and merge them with the merge train.</li>
      </ol>
      <p class="muted small">Already made the branch by hand? Type its name as the ID and the repos that have it are listed for you.</p>
      <div><button class="btn primary" onclick={() => navigate({ name: 'new' })}><Icon name="plus" />New change</button></div>
    </section>
  {/if}

  {#if app.inbox?.blocked?.length}
    <div class="row error">
      <Icon name="alert" color="var(--warn)" />
      <span class="warn small">Private PRs in {app.inbox.blocked.join(' and ')} aren't shown: {app.inbox.blocked.length === 1 ? "that organization hasn't" : "those organizations haven't"} approved Tandem.</span>
      <span></span>
      <button class="btn small" onclick={() => api.requestGitHubAccess().catch(fail)}>Request access<Icon name="external" size={12} /></button>
    </div>
  {/if}

  <section aria-label="Waiting on your review">
    <div class="eyebrow" class:warnlabel={review.length > 0}>Waiting on your review{app.inbox ? ` · ${review.length}` : ''}</div>
    {#if !app.inbox}
      {#each [0, 1, 2] as i (i)}<div class="row skeleton"></div>{/each}
    {:else}
      {#if app.inbox.reviewError}{@render failed(app.inbox.reviewError)}{/if}
      {#if review.length}
      <div class="group">
      {#each review as it (it.url)}
        <button class="row link" onclick={() => api.openURL(it.url)}>
          <div class="repo mono">{it.repo}#{it.number}</div>
          <div class="stack">
            <span class="title" class:draft={it.draft}>{it.title}</span>
            <span class="muted small meta"><span>by {it.author}</span>{#if it.draft}<span class="tag">draft</span>{/if}</span>
          </div>
          {@render age(it)}
          <span class="go small">Review<Icon name="external" size={12} /></span>
        </button>
      {/each}
      </div>
      {:else if !app.inbox.reviewError}
        <div class="row empty muted">Nobody is waiting on you.</div>
      {/if}
    {/if}
  </section>

  {#each [{ label: 'Needs you', list: needAction }, { label: 'Ready', list: ready }] as g (g.label)}
    {#if g.list.length}
      <section aria-label={g.label}>
        <div class="eyebrow">{g.label} · {g.list.length}</div>
        <div class="group">
        {#each g.list as c (c.id)}
          <button class="row link change" onclick={() => navigate({ name: 'change', id: c.id })}>
            <div class="repo mono accent" title={c.id}>{c.id}</div>
            <div class="stack">
              <span class="title">{c.title || 'Untitled change'}</span>
              <span class="small {c.tone}">{c.headline}</span>
            </div>
            <span class="go small">Open</span>
          </button>
        {/each}
        </div>
      </section>
    {/if}
  {/each}

  {#if cleanable.length}
    <section aria-label="Housekeeping">
      <div class="eyebrow">Housekeeping</div>
      <div class="row dashed">
        <div class="repo mono">{cleanable.length} landed change{cleanable.length === 1 ? '' : 's'}</div>
        <div class="stack">
          <span class="title">{cleanable.reduce((n, c) => n + c.branches.length, 0)} merged branches can go</span>
          <span class="muted small">{cleanable.map((c) => c.id).join(', ')} · every path is listed before anything is removed</span>
        </div>
        <div class="age"></div>
        <button class="btn small" onclick={() => (cleaning = true)}>Review cleanup</button>
      </div>
    </section>
  {/if}

  {#if !app.inbox}
    <section aria-label="Loading your PRs">
      <div class="eyebrow">Other open PRs</div>
      <div class="row skeleton"></div>
    </section>
  {:else if others.length || app.inbox.mineError}
    <section aria-label="Other open PRs">
      <div class="eyebrow">Other open PRs · {others.length}</div>
      {#if app.inbox.mineError}{@render failed(app.inbox.mineError)}{/if}
      {#if others.length}
      <div class="group">
      {#each others as it (it.url)}
        <button class="row link" onclick={() => api.openURL(it.url)}>
          <div class="repo mono">{it.repo}#{it.number}</div>
          <div class="stack">
            <span class="title" class:draft={it.draft}>{it.title}</span>
            <span class="muted small meta">{#if it.draft}<span class="tag">draft</span>{/if}<span>not tracked by Tandem</span></span>
          </div>
          {@render age(it)}
          <span class="go small">GitHub<Icon name="external" size={12} /></span>
        </button>
      {/each}
      </div>
      {/if}
    </section>
  {/if}
  </div>
</div>

{#snippet age(it: InboxItem)}
  <div class="age mono muted" title={it.updatedAt ? `Updated ${ago(it.updatedAt, now)} ago` : undefined}>{ago(it.updatedAt, now)}</div>
{/snippet}

{#snippet failed(error: string)}
  <div class="row error">
    <Icon name="alert" color="var(--warn)" />
    <span class="warn small selectable">Couldn't read GitHub: {error}</span>
    <span></span>
    <button class="btn small" disabled={app.inboxLoading} onclick={refresh}>Try again</button>
  </div>
{/snippet}

{#if cleaning}
  <CleanDialog items={cleanable} onclose={() => (cleaning = false)} />
{/if}

<style>
  /* The header stays put; only the list below it scrolls. Its scrollbar is always reserved so both edges line up with the header. */
  .page { height: 100%; box-sizing: border-box; padding: 0 32px; display: flex; flex-direction: column; gap: 26px; overflow: hidden; }
  .page > :not(.scroll) { flex-shrink: 0; }
  .scroll { flex: 1; min-height: 0; overflow-y: scroll; margin: 0 -32px; padding: 0 calc(32px - var(--scrollbar)) 32px 32px; display: flex; flex-direction: column; gap: 26px; }
  header { display: flex; justify-content: space-between; align-items: flex-end; padding-top: 28px; }
  .head-end { display: flex; align-items: center; gap: 12px; }
  .sub-head { min-height: 1lh; }
  h1 { margin: 4px 0 0; font-family: var(--display); font-weight: 700; font-size: 30px; }
  .small { font-size: 12px; }
  section { display: flex; flex-direction: column; gap: 8px; }
  .warnlabel { color: var(--warn-text); }
  .row {
    display: grid; grid-template-columns: 180px minmax(0, 1fr) 56px auto; gap: 18px; align-items: center;
    padding: 13px 18px; background: var(--panel); border: 1px solid var(--line); border-radius: 12px;
    text-align: left; color: var(--text);
  }
  .welcome { display: flex; flex-direction: column; gap: 10px; padding: 20px 22px; background: var(--panel); border: 1px solid var(--line); border-radius: 12px; font-size: 14px; line-height: 1.55; }
  .welcome h2 { margin: 0; font-size: 17px; font-weight: 600; }
  .welcome p, .welcome ol { margin: 0; }
  .welcome ol { padding-left: 1.3em; display: flex; flex-direction: column; gap: 4px; }
  .row.empty { display: block; background: transparent; border-style: dashed; }
  .row.dashed { background: transparent; border-style: dashed; }
  .row.link { cursor: pointer; }
  .row.link:hover { background: var(--raised); }
  .group { display: flex; flex-direction: column; background: var(--panel); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
  .group .row { border: 0; border-radius: 0; background: transparent; }
  .group .row + .row { border-top: 1px solid var(--line); }
  .group .row.link:hover { background: var(--raised); }
  .group .row.link:active { background: var(--hover); }
  .row.error { grid-template-columns: 16px minmax(0, 1fr) 0 auto; }
  .row.change { grid-template-columns: 180px minmax(0, 1fr) auto; }
  .group { container-type: inline-size; }
  /* A narrow window gives the title the room; each ID keeps its full text in a tooltip. */
  @container (max-width: 700px) { .row.change { grid-template-columns: 120px minmax(0, 1fr) auto; } }
  .row.skeleton { height: 64px; padding: 0; animation: pulse 1.4s ease-in-out infinite; }
  @keyframes pulse { 50% { opacity: 0.5; } }
  .go { display: inline-flex; align-items: center; gap: 4px; color: var(--muted); }
  .title.draft { color: var(--text-2); font-weight: 400; }
  .meta { display: flex; align-items: center; gap: 6px; }
  .tag { padding: 0 6px; border-radius: 5px; background: var(--raised); color: var(--muted); font-size: 11px; line-height: 16px; }
  .repo { font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-2); }
  .accent { color: var(--accent-text); }
  .stack { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
  .title { font-size: 14.5px; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .age { font-size: 12px; text-align: right; }
</style>
