<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { slide } from 'svelte/transition'
  import { api } from '@lib/api'
  import { isKey, parseTicket } from '@lib/jira'
  import { looksShared, navigate, openShared } from '@lib/state.svelte'
  import { isRetest, lastTest, loadQueue, loadState, queueCI, tester, type QueueSort, type QueueView } from '@lib/tester.svelte'
  import { ago, shortRepo } from '@lib/format'
  import type { QueueItem } from '@lib/types'
  import Icon from './Icon.svelte'
  import Picker from './Picker.svelte'

  const reduceMotion = matchMedia('(prefers-reduced-motion: reduce)').matches

  // Jira is reread every two minutes while the page is open.
  const AUTO_REFRESH = 120_000

  onMount(() => { loadQueue(false); loadState() })
  let now = $state(Date.now())
  // A failed load leaves queue.at behind, so retries wait from the last attempt.
  let tried = 0
  const tick = setInterval(() => {
    now = Date.now()
    const at = tester.queue?.at ? Date.parse(tester.queue.at) : 0
    if (!tester.queueLoading && !tester.queue?.loading && now - Math.max(at, tried) > AUTO_REFRESH) {
      tried = now
      loadQueue(true)
    }
  }, 5_000)
  onDestroy(() => clearInterval(tick))

  let find = $state('')
  let findError = $state('')
  function open() {
    const text = find.trim()
    if (looksShared(text)) {
      find = findError = ''
      openShared(text)
      return
    }
    const key = parseTicket(text)?.key ?? text.toUpperCase()
    if (!isKey(key)) {
      findError = 'Paste a Jira link or a tester link, or type a key like DEV-123'
      return
    }
    find = findError = ''
    navigate({ name: 'test', id: key })
  }

  function ci(item: QueueItem): { text: string; tone: 'ok' | 'warn' | 'muted' } {
    const n = item.prs.length
    switch (queueCI(item)) {
      case 'loading': return { text: 'finding PRs…', tone: 'muted' }
      case 'none': return { text: 'no open PRs: may already be on main', tone: 'muted' }
      case 'failing': {
        const failing = item.prs.filter((p) => p.fail > 0).length
        return { text: `${failing === n && n > 1 ? 'all' : failing} failing CI · not ready`, tone: 'warn' }
      }
      case 'running': return { text: 'CI running', tone: 'muted' }
      case 'passing': return { text: n === 1 ? 'CI passing' : `CI passing on all ${n}`, tone: 'ok' }
    }
  }

  const URGENT = ['highest', 'blocker', 'critical', 'high']
  function priorityRank(p: string): number {
    const i = ['blocker', 'critical', 'highest', 'high', 'medium', 'low', 'lowest'].indexOf(p.toLowerCase())
    return i < 0 ? 4 : i
  }
  const since = (i: QueueItem) => Date.parse(i.statusSince || i.updated) || 0

  function waiting(item: QueueItem): string {
    if (item.statusSince) return `Waiting ${ago(item.statusSince, now)} in ${item.status}`
    return item.updated ? `Updated ${ago(item.updated, now)} ago` : ''
  }

  const waitingShort = (item: QueueItem) => (item.statusSince ? ago(item.statusSince, now) : item.updated ? `${ago(item.updated, now)} ago` : '')

  function retestNote(key: string): string {
    const r = lastTest(key)
    return r ? `Retest · you failed it ${ago(r.at, now)} ago` : ''
  }

  const f = tester.filters
  const VIEWS: { id: QueueView; label: string }[] = [
    { id: 'all', label: 'All' },
    { id: 'ready', label: 'Ready to go' },
    { id: 'retests', label: 'Retests' },
  ]
  const SORTS: { id: QueueSort; label: string }[] = [
    { id: 'waiting', label: 'Waiting longest' },
    { id: 'priority', label: 'Priority' },
    { id: 'updated', label: 'Recently updated' },
  ]
  const UNASSIGNED = 'Unassigned'

  const items = $derived(tester.queue?.items ?? [])
  const statuses = $derived.by(() => {
    const q = tester.queue
    if (!q) return []
    return [...new Set([...q.statuses, ...q.items.map((i) => i.status).filter((s) => !q.statuses.includes(s))])]
  })
  const repos = $derived([...new Set(items.flatMap((i) => i.prs.map((p) => p.repo)))].sort())
  const assignees = $derived([...new Set(items.map((i) => i.assignee || UNASSIGNED))].sort())

  function inView(i: QueueItem, view: QueueView): boolean {
    if (view === 'ready') return queueCI(i) === 'passing'
    if (view === 'retests') return isRetest(i.key)
    return true
  }
  const counts = $derived(Object.fromEntries(VIEWS.map((v) => [v.id, items.filter((i) => inView(i, v.id)).length])))

  const filtering = $derived(!!(f.text.trim() || f.view !== 'all' || f.status || f.repo || f.assignee))
  function clearFilters() {
    Object.assign(f, { view: 'all', text: '', status: '', repo: '', assignee: '' })
  }

  const shown = $derived.by(() => {
    const text = f.text.trim().toLowerCase()
    const out = items.filter((i) =>
      inView(i, f.view) &&
      (!text || `${i.key} ${i.summary} ${i.assignee}`.toLowerCase().includes(text)) &&
      (!f.status || i.status === f.status) &&
      (!f.repo || !i.prsLoaded || i.prs.some((p) => p.repo === f.repo)) &&
      (!f.assignee || (i.assignee || UNASSIGNED) === f.assignee))
    if (f.sort === 'waiting') out.sort((a, b) => since(a) - since(b))
    else if (f.sort === 'updated') out.sort((a, b) => (Date.parse(b.updated) || 0) - (Date.parse(a.updated) || 0))
    else out.sort((a, b) => priorityRank(a.priority) - priorityRank(b.priority) || since(a) - since(b))
    return out
  })

  // Grouped by status, in the order the statuses are listed in Settings.
  const groups = $derived(
    statuses.map((status) => ({ status, items: shown.filter((i) => i.status === status) })).filter((g) => g.items.length),
  )
  // The one ticket to suggest: the first shown whose CI passes.
  const suggested = $derived(tester.state.sessions.length ? '' : (groups.flatMap((g) => g.items).find((i) => queueCI(i) === 'passing')?.key ?? ''))

  const busy = $derived(tester.queueLoading || !!tester.queue?.loading)
  const done = $derived(tester.finished)
  // Success needs nothing from the tester, so it clears itself; repos left behind stay until dismissed.
  $effect(() => {
    const d = done
    if (!d?.outcome.done) return
    const t = setTimeout(() => { if (tester.finished === d) tester.finished = null }, 8000)
    return () => clearTimeout(t)
  })
</script>

<div class="page">
  <header style="--wails-draggable: drag">
    <div class="heading">
      <div class="mono muted small status" role="status">
        <span class="status-text">{#if tester.queueLoading}Reading Jira…
        {:else if tester.queue?.setup}Jira isn't set up
        {:else if tester.queue?.error}Couldn't read Jira
        {:else if tester.queue?.loading}Finding PRs on GitHub…
        {:else if tester.queue?.at}{items.length} ticket{items.length === 1 ? '' : 's'}{tester.queue.statuses.length ? ` in ${tester.queue.statuses.join(', ')}` : ''} · updated {ago(tester.queue.at, now)} ago
        {:else}Tickets ready to test, with their PRs on GitHub{/if}</span>
        <button class="icon-btn tiny" style="--wails-draggable: no-drag" disabled={busy} onclick={() => loadQueue(true)} aria-label="Refresh now" title="Refresh now · rereads every 2 minutes">
          <Icon name={busy ? 'running' : 'refresh'} size={13} spin={busy} />
        </button>
      </div>
      <h1>Ready to test</h1>
    </div>
    <form class="find" style="--wails-draggable: no-drag" onsubmit={(e) => { e.preventDefault(); open() }}>
      <Icon name="link" />
      {#if findError}<span class="small warn find-error" id="find-error" role="alert">{findError}</span>{/if}
      <input class="input mono"
             bind:value={find}
             oninput={() => (findError = '')}
             placeholder="Tester or Jira link"
             aria-label="Find a change to test"
             aria-invalid={!!findError}
             aria-describedby={findError ? 'find-error' : undefined} />
    </form>
  </header>
  <div class="bar" class:on={busy} aria-hidden="true"><div></div></div>

  {#if items.length}
    <div class="filters" role="search" aria-label="Filter tickets">
      <div class="search">
        <Icon name="search" size={14} />
        <input class="input" bind:value={f.text} placeholder="Filter key, title, person" aria-label="Filter by key, title or person" />
      </div>
      <div class="segmented" role="group" aria-label="Quick views">
        {#each VIEWS as v (v.id)}
          <button class:on={f.view === v.id} aria-pressed={f.view === v.id} onclick={() => (f.view = v.id)}>{v.label} <span class="mono">{counts[v.id]}</span></button>
        {/each}
      </div>
      {#if statuses.length > 1}
        <Picker bind:value={f.status} label="Status" placeholder="Status: any" mono={false}
                options={[{ value: '', label: 'Status: any' }, ...statuses.map((s) => ({ value: s, label: s }))]} />
      {/if}
      {#if repos.length > 1}
        <Picker bind:value={f.repo} label="Repo" placeholder="Repo: any" mono={false}
                options={[{ value: '', label: 'Repo: any' }, ...repos.map((r) => ({ value: r, label: shortRepo(r) }))]} />
      {/if}
      {#if assignees.length > 1}
        <Picker bind:value={f.assignee} label="Assignee" placeholder="Assignee: any" mono={false}
                options={[{ value: '', label: 'Assignee: any' }, ...assignees.map((a) => ({ value: a, label: a }))]} />
      {/if}
      {#if filtering}
        <span class="small muted">{shown.length} of {items.length}</span>
        <button class="btn small" onclick={clearFilters}>Clear</button>
      {/if}
      <span class="grow"></span>
      <span class="sort small muted">Sort
        <Picker bind:value={f.sort} label="Sort" placeholder="Sort" mono={false} align="end"
                options={SORTS.map((s) => ({ value: s.id, label: s.label }))} />
      </span>
    </div>
  {/if}

  <div class="scroll">
  {#if done}
    <section class="done" class:bad={!done.outcome.done} aria-label="Testing finished" transition:slide={{ duration: reduceMotion ? 0 : 220 }}>
      <div class="done-head">
        <div class="stack">
          <span class="strong">{done.outcome.done ? `Every repo is back on main` : `Some repos are still on ${done.key}`}</span>
          {#if done.verdict}<span class="small sub">{done.verdict}.</span>{/if}
        </div>
        <button class="btn small" onclick={() => (tester.finished = null)}>Dismiss</button>
      </div>
      <ul>
        {#each done.outcome.steps as s (s.repo)}
          <li>
            <Icon name={s.ok ? 'check' : 'x'} color={s.ok ? 'var(--ok)' : 'var(--warn)'} />
            <span><span class="mono">{s.repo}</span> <span class:sub={s.ok} class:warn={!s.ok}>{s.message}</span></span>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if tester.queue?.setup}
    <div class="note">
      <Icon name="alert" color="var(--warn)" />
      <span class="grow">{tester.queue.setup}</span>
      <button class="btn small" onclick={() => navigate({ name: 'settings' })}>Open Settings</button>
    </div>
  {:else if tester.queue?.error}
    <div class="note"><Icon name="alert" color="var(--warn)" /><span class="grow warn selectable">Couldn't read Jira: {tester.queue.error}</span><button class="btn small" disabled={busy} onclick={() => loadQueue(true)}>Try again</button></div>
  {/if}
  {#if tester.queue?.prError}
    <div class="note"><Icon name="alert" color="var(--warn)" /><span class="grow warn selectable">{tester.queue.prError}</span></div>
  {/if}

  {#if !tester.queue}
    <section class="group" aria-label="Loading">
      {#each [0, 1, 2] as i (i)}<div class="row skeleton"></div>{/each}
    </section>
  {:else if !tester.queue.setup && !tester.queue.error && items.length === 0}
    <p class="muted">No tickets in {tester.queue.statuses.join(' or ')} right now. You can still open any ticket above.</p>
  {:else if filtering && shown.length === 0}
    <p class="muted">No tickets match these filters. <button class="link" onclick={clearFilters}>Clear filters</button></p>
  {/if}

  {#each groups as g (g.status)}
    <section class="group" aria-label={g.status}>
      <div class="cells head eyebrow"><span class="span2">{g.status} · {g.items.length}</span><span>PRs</span><span class="wide">Assignee</span><span class="wide right">Waiting</span><span></span></div>
      {#each g.items as item (item.key)}
        {@const c = ci(item)}
        {@const testing = tester.state.sessions.some((s) => s.key === item.key)}
        {@const retest = retestNote(item.key)}
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
        <article class="cells row" class:testing onclick={(e) => { if (!(e.target as HTMLElement).closest('button')) navigate({ name: 'test', id: item.key }) }}>
          <button class="link mono key" onclick={() => api.openURL(item.url)}>{item.key}</button>
          <div class="stack">
            <button class="title" onclick={() => navigate({ name: 'test', id: item.key })}>{item.summary}</button>
            <div class="meta small">
              {#if item.priority}<span class:urgent={URGENT.includes(item.priority.toLowerCase())} class:muted={!URGENT.includes(item.priority.toLowerCase())}>{item.priority}</span>{/if}
              {#if item.type}<span class="muted">{item.type}</span>{/if}
              <span class="narrow sub">{item.assignee || UNASSIGNED}</span>
              <span class="narrow muted" title={waiting(item)}>{waitingShort(item)}</span>
              {#if retest}<span class="tag warn-tag">{retest}</span>{/if}
            </div>
          </div>
          <div class="stack">
            <span class="ci small"><span class="dot {c.tone}"></span><span class={c.tone}>{c.text}</span></span>
            {#if item.prs.length}
              <div class="chips">
                {#each item.prs as p (p.url)}
                  <button class="chip mono" onclick={() => api.openURL(p.url)} title="Open the PR on GitHub">{shortRepo(p.repo)} #{p.number}</button>
                {/each}
              </div>
            {/if}
          </div>
          <span class="wide small sub">{item.assignee || UNASSIGNED}</span>
          <span class="wide small muted right" title={waiting(item)}>{waitingShort(item)}</span>
          <div class="act">
            <button class="btn small" class:primary={testing || item.key === suggested} onclick={() => navigate({ name: 'test', id: item.key })}>
              {testing ? 'Testing now →' : isRetest(item.key) ? 'Retest' : 'Test'}
            </button>
          </div>
        </article>
      {/each}
    </section>
  {/each}
  </div>
</div>

<style>
  /* The header stays put; only the list below it scrolls. */
  .page { height: 100%; box-sizing: border-box; padding: 0 32px; display: flex; flex-direction: column; gap: 14px; overflow: hidden; }
  .page > :not(.scroll) { flex-shrink: 0; }
  .scroll { flex: 1; min-height: 0; overflow-y: scroll; margin: 0 -32px; padding: 0 calc(32px - var(--scrollbar)) 32px 32px; display: flex; flex-direction: column; gap: 16px; }
  header { padding-top: 28px; display: flex; justify-content: space-between; align-items: flex-end; gap: 24px; }
  .heading { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
  .status { display: flex; align-items: center; gap: 6px; min-height: 22px; }
  .status-text { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tiny { width: 22px; height: 22px; }
  h1 { margin: 0; font-family: var(--display); font-weight: 700; font-size: 30px; line-height: 1.15; }
  .small { font-size: 12px; }
  .grow { flex: 1; min-width: 0; }
  .stack { display: flex; flex-direction: column; gap: 5px; }
  .strong { font-weight: 600; font-size: 15px; }
  .sub { color: var(--text-2); }
  .find { position: relative; flex: 0 0 320px; }
  .find :global(svg) { position: absolute; left: 12px; top: 50%; transform: translateY(-50%); color: var(--muted); pointer-events: none; }
  .find .input { width: 100%; padding-left: 36px; font-size: 13px; }
  /* Above the input, in the header's free space, so an error moves nothing. */
  .find-error { position: absolute; right: 0; bottom: calc(100% + 6px); white-space: nowrap; }
  /* A thin sweep under the header while Jira or GitHub is being read. */
  .bar { height: 2px; margin: -4px 0 -10px; border-radius: 1px; overflow: hidden; background: transparent; }
  .bar.on { background: var(--line); }
  .bar > div { width: 30%; height: 100%; background: var(--accent-text); transform: translateX(-100%); }
  .bar.on > div { animation: sweep 1.1s linear infinite; }
  @keyframes sweep { to { transform: translateX(340%); } }
  @media (prefers-reduced-motion: reduce) {
    .bar.on > div { animation: pulse 1.4s ease-in-out infinite; width: 100%; transform: none; }
  }
  .filters { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .filters .input { min-height: 30px; font-size: 13px; }
  .filters :global(.picker-trigger) { width: auto; max-width: 190px; min-height: 30px; font-size: 13px; }
  .search { position: relative; flex: 1; min-width: 190px; max-width: 240px; }
  .search :global(svg) { position: absolute; left: 10px; top: 50%; transform: translateY(-50%); color: var(--muted); pointer-events: none; }
  .search .input { width: 100%; padding-left: 30px; }
  .sort { display: flex; align-items: center; gap: 8px; }
  .note { display: flex; gap: 12px; align-items: center; padding: 10px 12px 10px 14px; border-radius: 10px; background: var(--panel); border: 1px solid var(--line-2); font-size: 13px; }
  .done { display: flex; flex-direction: column; gap: 12px; padding: 16px 18px; border-radius: 12px; background: var(--ok-bg); border: 1px solid var(--ok-border); }
  .done.bad { background: var(--warn-row); border-color: var(--warn-border); }
  .done-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; }
  .done ul { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 8px; font-size: 13px; }
  .done li { display: grid; grid-template-columns: 16px minmax(0, 1fr); gap: 10px; align-items: start; }
  p { margin: 0; }
  .group { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; flex-shrink: 0; background: var(--panel); container-type: inline-size; }
  .cells { display: grid; grid-template-columns: 100px minmax(0, 1fr) 220px 130px 80px 110px; gap: 16px; align-items: center; padding: 12px 16px; }
  .cells > * { min-width: 0; }
  .head { padding: 10px 16px; border-bottom: 1px solid var(--line); }
  .span2 { grid-column: span 2; }
  .right { text-align: right; }
  .row { border-top: 1px solid var(--line); background: var(--bg); }
  .head + .row { border-top: 0; }
  .row.testing { background: var(--ok-bg); }
  article.row { cursor: pointer; }
  article.row:hover { background: var(--panel); }
  article.row.testing:hover { background: var(--ok-bg); }
  .key { justify-self: start; font-size: 13px; }
  .ci { display: flex; align-items: center; gap: 8px; }
  .dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; background: var(--muted); }
  .dot.ok { background: var(--ok); }
  .dot.warn { background: var(--warn); }
  .row.skeleton { height: 64px; padding: 0; border-top: 1px solid var(--line); animation: pulse 1.4s ease-in-out infinite; }
  .row.skeleton:first-child { border-top: 0; }
  @keyframes pulse { 50% { opacity: 0.5; } }
  .meta { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .narrow { display: none; }
  .narrow::before { content: '·'; margin-right: 8px; color: var(--muted); }
  .meta:not(:has(> :not(.narrow))) { display: none; }
  /* Small windows: assignee and waiting move under the title so the title keeps its room. */
  @container (max-width: 820px) {
    .cells { grid-template-columns: 84px minmax(0, 1fr) minmax(0, 190px) auto; }
    .wide { display: none; }
    .narrow { display: inline; }
    .meta, .meta:not(:has(> :not(.narrow))) { display: flex; }
  }
  .urgent { color: var(--warn-text); }
  .tag { font-size: 11.5px; padding: 1px 8px; border-radius: 999px; white-space: nowrap; }
  .warn-tag { color: var(--warn-text); background: var(--warn-bg); border: 1px solid var(--warn-border); }
  .title { border: 0; background: none; padding: 0; color: var(--text); font: inherit; font-size: 14px; font-weight: 500; text-align: left; cursor: pointer; }
  .title { transition: transform 160ms var(--ease-out); transform-origin: left center; }
  .title:hover, article.row:hover .title { color: var(--accent-text); text-decoration: underline; text-underline-offset: 3px; }
  .title:active { transform: scale(0.98); }
  @media (prefers-reduced-motion: reduce) { .title { transition: none; } .title:active { transform: none; } }
  .chips { display: flex; gap: 6px; flex-wrap: wrap; }
  .chip { padding: 2px 7px; border-radius: 6px; border: 1px solid var(--line-2); background: var(--raised); font-size: 11.5px; color: var(--text-2); cursor: pointer; }
  .chip:hover { color: var(--text); }
  .act { display: flex; justify-content: flex-end; }
  .ok { color: var(--ok-text); }
  .link { border: 0; background: none; padding: 0; color: var(--accent-text); cursor: pointer; }
  .link:hover { color: var(--link-hover); }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .note { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .done { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .group { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
</style>
