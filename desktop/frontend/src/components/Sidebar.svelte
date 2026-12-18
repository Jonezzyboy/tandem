<script lang="ts">
  import { tick } from 'svelte'
  import { api } from '@lib/api'
  import { activeEntries, app, checkOut, fail, navigate, switching } from '@lib/state.svelte'
  import { keyInBranch } from '@lib/jira'
  import { group, landed as isLanded, stackName, top, type Entry } from '@lib/stacks'
  import Icon from './Icon.svelte'
  import Kbd from './Kbd.svelte'
  import Avatar from './Avatar.svelte'
  import { installUpdate, prefs, restartToUpdate, shortcutFor } from '@lib/settings.svelte'
  import { keycaps } from '@lib/keys'
  import type { ChangeSummary } from '@lib/types'

  const reviewCount = $derived(app.inbox?.review?.length ?? 0)
  const active = $derived(activeEntries())
  const landed = $derived(group(app.changes).filter(isLanded))
  const currentChange = $derived(app.route.name === 'change' ? app.route.id : '')
  // Only ever opened for you, so cleaning up the landed change on screen leaves it open.
  let landedOpen = $state(false)
  $effect(() => {
    if (landed.some((e) => e.parts.some((p) => p.id === currentChange))) landedOpen = true
  })

  const COLLAPSED = 'tandem.collapsedStacks'
  let collapsed = $state<Record<string, boolean>>(loadCollapsed())
  let showMerged = $state<Record<string, boolean>>({})

  function loadCollapsed(): Record<string, boolean> {
    try {
      return JSON.parse(localStorage.getItem(COLLAPSED) ?? '{}')
    } catch {
      return {}
    }
  }

  // With no choice recorded, a stack is open only while it holds the change on screen.
  function expanded(e: Entry): boolean {
    const c = collapsed[e.key]
    return c === undefined ? e.parts.some((p) => p.id === currentChange) : !c
  }

  function toggleStack(e: Entry) {
    collapsed[e.key] = expanded(e)
    try { localStorage.setItem(COLLAPSED, JSON.stringify(collapsed)) } catch {}
  }

  type PartState = 'merged' | 'open' | 'blocked' | 'failing' | 'none'
  const STATES: Record<PartState, string> = { merged: 'merged', open: 'open', blocked: 'blocked', failing: 'failing', none: 'without a PR' }
  const partState = (p: ChangeSummary): PartState =>
    p.merged ? 'merged' : !p.remote ? 'none' : p.failing ? 'failing' : p.blocked ? 'blocked' : 'open'

  function tally(e: Entry): Record<PartState, number> {
    const t = { merged: 0, open: 0, blocked: 0, failing: 0, none: 0 }
    for (const p of e.parts) t[partState(p)]++
    return t
  }

  const barLabel = (e: Entry) =>
    Object.entries(tally(e)).filter(([, n]) => n).map(([s, n]) => `${n} ${STATES[s as PartState]}`).join(', ')

  function summary(e: Entry): { text: string; tone: string } {
    const t = tally(e)
    if (t.failing) return { text: `${t.failing} failing`, tone: 'warn' }
    if (t.blocked) return { text: `${t.blocked} blocked`, tone: 'muted' }
    if (t.none) return { text: `${t.none} without a PR`, tone: 'muted' }
    return { text: t.merged === e.parts.length ? 'all parts merged' : 'all parts ready to merge', tone: 'ok' }
  }

  const flat = (entries: Entry[]) => entries.flatMap((e) => e.parts.map((p) => p.id))

  let query = $state('')
  const matches = $derived.by(() => {
    const terms = query.toLowerCase().split(/\s+/).filter(Boolean)
    return app.changes.filter((c) => terms.every((t) => `${c.id} ${c.title}`.toLowerCase().includes(t)))
  })

  function onSearchKey(e: KeyboardEvent) {
    if (e.key === 'Escape') query = ''
    else if (e.key === 'Enter' && matches[0]) {
      navigate({ name: 'change', id: matches[0].id })
      query = ''
    }
  }

  // Pointer-driven rather than HTML5 drag-and-drop. A grabbed row lifts off as a floating card that
  // follows the pointer anywhere; its place in the list becomes an invisible placeholder that the
  // other rows slide around. Over the list it previews where it would land; let go off the list and it
  // goes back where it was.
  const ROW_GAP = 2
  const THRESHOLD = 4
  // How far outside the list, sideways, the card still counts as over it.
  const SLOP = 24
  interface Drag {
    id: string; from: number; to: number; tops: number[]; heights: number[]; el: HTMLElement
    startX: number; startY: number; x: number; y: number; grabX: number; grabY: number; width: number; moved: boolean
  }
  let drag = $state<Drag | null>(null)
  // The card gliding into its slot after a drop; its row stays hidden until it lands.
  let landing = $state<{ id: string; left: number; top: number } | null>(null)
  let listEl = $state<HTMLElement>()
  let justDragged = false
  // The open stack being dragged, folded to its header until it lands so the card stays one row tall.
  let folding = $state<string | null>(null)

  function measure(d: Drag) {
    const rects = [...listEl!.querySelectorAll<HTMLElement>(':scope > .change-wrap')].map((w) => w.getBoundingClientRect())
    d.tops = rects.map((q) => q.top)
    d.heights = rects.map((q) => q.height)
  }

  async function move(key: string, to: number) {
    const entries = [...active]
    const from = entries.findIndex((e) => e.key === key)
    if (from < 0 || to < 0 || to > entries.length || to === from || to === from + 1) return
    const [e] = entries.splice(from, 1)
    entries.splice(to > from ? to - 1 : to, 0, e)
    const ids = [...flat(entries), ...flat(landed)]
    const prev = app.changes
    app.changes = ids.map((i) => prev.find((c) => c.id === i)!)
    try {
      await api.reorder(ids)
    } catch (e) {
      app.changes = prev
      fail(e)
    }
  }

  // The offset that puts row i where it sits while dragging: the dragged row's placeholder at the
  // slot it would land in, and the rows between there and its old place shifted to make room.
  function shift(i: number): string | null {
    if (!drag?.moved) return null
    const { from, to, tops, heights } = drag
    const room = heights[from] + ROW_GAP
    if (i === from) {
      const top = to > from ? tops[to] + heights[to] - heights[from] : tops[to]
      return `translateY(${top - tops[from]}px)`
    }
    if (from < to && i > from && i <= to) return `translateY(${-room}px)`
    if (to < from && i >= to && i < from) return `translateY(${room}px)`
    return null
  }

  // Where row i sits while dragging, so its ⌘ shortcut previews the order it would land in.
  function slot(i: number): number {
    if (!drag?.moved) return i
    const { from, to } = drag
    if (i === from) return to
    if (from < to && i > from && i <= to) return i - 1
    if (to < from && i >= to && i < from) return i + 1
    return i
  }

  function onPointerDown(e: PointerEvent, id: string, i: number) {
    if (e.button !== 0 || landing || (e.target as HTMLElement).closest('.quick-switch, .fold') || !listEl) return
    const el = e.currentTarget as HTMLElement
    const r = el.getBoundingClientRect()
    drag = {
      id, from: i, to: i, tops: [], heights: [], el,
      startX: e.clientX, startY: e.clientY, x: e.clientX, y: e.clientY, grabX: e.clientX - r.left, grabY: e.clientY - r.top, width: r.width, moved: false,
    }
    measure(drag)
    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', onPointerUp)
    window.addEventListener('pointercancel', onPointerUp)
  }

  // Where the card is drawn: under the pointer, but never past the window's edge.
  function cardAt(d: Drag): { left: number; top: number } {
    return {
      left: Math.min(Math.max(d.x - d.grabX, 0), Math.max(window.innerWidth - d.width, 0)),
      top: Math.min(Math.max(d.y - d.grabY, 0), Math.max(window.innerHeight - d.heights[d.from], 0)),
    }
  }

  function overList(d: Drag): boolean {
    const r = listEl!.getBoundingClientRect()
    const last = d.tops.length - 1
    return d.x > r.left - SLOP && d.x < r.right + SLOP && d.y > d.tops[0] - 40 && d.y < d.tops[last] + d.heights[last] + 40
  }

  function onPointerMove(e: PointerEvent) {
    if (!drag) return
    if (!drag.moved && Math.hypot(e.clientX - drag.startX, e.clientY - drag.startY) < THRESHOLD) return
    if (!drag.moved) {
      // Keeps moves and the release coming while the pointer is outside the window.
      try { drag.el.setPointerCapture(e.pointerId) } catch {}
      const entry = active[drag.from]
      if (entry.parts.length > 1 && expanded(entry)) {
        folding = entry.key
        const d = drag
        tick().then(() => {
          if (drag !== d) return
          measure(d)
          d.grabY = Math.min(d.grabY, d.heights[d.from] - 8)
        })
      }
    }
    drag.moved = true
    drag.x = e.clientX
    drag.y = e.clientY
    const { from, tops, heights } = drag
    if (!overList(drag)) {
      drag.to = from
      return
    }
    // A row makes way once the card's leading edge is a third of the way into it, so rows slide aside
    // before the card covers them.
    const top = drag.y - drag.grabY
    const bottom = top + heights[from]
    const below = tops.filter((t, j) => j > from && bottom > t + heights[j] / 3).length
    const above = tops.filter((t, j) => j < from && top < t + heights[j] * (2 / 3)).length
    drag.to = from + below - above
  }

  async function onPointerUp(e: PointerEvent) {
    window.removeEventListener('pointermove', onPointerMove)
    window.removeEventListener('pointerup', onPointerUp)
    window.removeEventListener('pointercancel', onPointerUp)
    const d = drag
    if (!d?.moved) {
      drag = null
      return
    }
    // The click that follows a drag must not open the change.
    justDragged = true
    setTimeout(() => (justDragged = false))
    const to = e.type === 'pointerup' && overList(d) ? d.to : d.from
    // Rows drop their offsets as the list reorders under them; animating that would double the move.
    const rows = [...listEl!.querySelectorAll<HTMLElement>(':scope > .change-wrap')]
    for (const r of rows) r.style.transition = 'none'
    landing = { id: d.id, ...cardAt(d) }
    drag = null
    if (to !== d.from) move(d.id, to > d.from ? to + 1 : to)
    await tick()
    rows.forEach((r) => r.getBoundingClientRect())
    for (const r of rows) r.style.transition = ''
    // Glide the card into the row's slot, then show the row in its place.
    const slotRect = d.el.getBoundingClientRect()
    requestAnimationFrame(() => {
      if (landing) landing = { id: d.id, left: slotRect.left, top: slotRect.top }
    })
    setTimeout(() => {
      landing = null
      folding = null
    }, 200)
  }

  async function onKey(e: KeyboardEvent, id: string, i: number) {
    if (!e.altKey || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return
    e.preventDefault()
    await move(id, e.key === 'ArrowUp' ? i - 1 : i + 2)
    await tick()
    document.querySelector<HTMLElement>(`[data-change="${CSS.escape(id)}"]`)?.focus()
  }
</script>

{#snippet rowBody(c: ChangeSummary, n: number)}
  <span class="row">
    <span class="id-line">
      <span class="mono id" title={c.id}>{c.id}</span>
      {#if c.checkedOut}<span class="live" title="Checked out in every repo" aria-label="checked out"></span>{/if}
    </span>
    {#if n < 9}<Kbd keys={['⌘', String(n + 1)]} />{/if}
  </span>
  <span class="title">{c.title || 'Untitled change'}</span>
  <span class="status">
    {#if c.part}
      <span class="part" title={c.parent ? `Part ${c.part} of a stack, on ${c.parent}` : 'Bottom part of a stack'}><Icon name="stack" size={11} />Part {c.part}</span>
    {/if}
    <span class="headline {c.tone}" title="Legs are the change's repos. Blocked ones have a PR that can't merge yet: a draft, failing CI, or awaiting review.">{c.headline}</span>
  </span>
{/snippet}

{#snippet quickSwitch(c: ChangeSummary)}
  {#if !c.worktrees && !c.checkedOut && c.legs > 0 && !c.merged}
    <button class="icon-btn quick-switch" class:busy={switching[c.id]} onclick={() => checkOut(c.id)}
      aria-label="Check out {c.id} in every repo" title="Check out {c.id} in every repo" disabled={switching[c.id]}>
      <Icon name="branch" size={14} spin={switching[c.id]} />
    </button>
  {/if}
{/snippet}

{#snippet stackBody(entry: Entry, n: number, live: boolean, i = -1)}
  {@const root = entry.parts[0]}
  {@const name = stackName(entry)}
  {@const open = expanded(entry) && folding !== entry.key}
  {@const merged = entry.parts.filter((p) => p.merged && !isLanded(entry))}
  {@const shown = showMerged[entry.key] ? entry.parts : entry.parts.filter((p) => !merged.includes(p))}
  {@const within = entry.parts.some((p) => p.id === currentChange)}
  {@const sum = summary(entry)}
  <div class="stack" class:open>
    <div class="stack-head" class:active={!open && within}>
      <!-- Covers the row, so the parts toggle can sit in its ID line without nesting buttons. -->
      <button class="change stack-name" data-change={live ? entry.key : undefined}
        onclick={() => { if (!justDragged) navigate({ name: 'change', id: top(entry).id }) }}
        onkeydown={(e) => i >= 0 && onKey(e, entry.key, i)}
        aria-label="{root.id} · {name || 'Untitled change'} · {sum.text}"
        title="Opens part {top(entry).part}. Drag, or ⌥↑ ⌥↓, to reorder the stack"></button>
      <span class="row">
        <span class="id-line">
          <span class="mono id" title={root.id}>{keyInBranch(root.id) || root.id}</span>
          <button class="parts-toggle" aria-expanded={open} aria-label="{open ? 'Hide' : 'Show'} the {entry.parts.length} parts of {name || root.id}"
            onclick={() => toggleStack(entry)}>
            {entry.parts.length} parts
            <svg class="chevron" class:open width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8"
              stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 6l4 4 4-4" /></svg>
          </button>
        </span>
        {#if n < 9}<Kbd keys={['⌘', String(n + 1)]} />{/if}
      </span>
      <span class="title">{name || 'Untitled change'}</span>
      <span class="segments" role="img" aria-label={barLabel(entry)}>
        {#each entry.parts as p (p.id)}<span class="seg {partState(p)}"></span>{/each}
      </span>
      {#if !open}<span class="headline {sum.tone}">{sum.text}</span>{/if}
    </div>
    {#if open}
      <div class="parts" role="list" aria-label="Parts of {name || root.id}">
        {#if merged.length}
          <button class="fold merged-fold" onclick={() => (showMerged[entry.key] = !showMerged[entry.key])} aria-expanded={!!showMerged[entry.key]}>
            {merged.length} merged · {showMerged[entry.key] ? 'hide' : 'show'}
          </button>
        {/if}
        {#each shown as p (p.id)}
          <div class="part-wrap" role="listitem">
            <button class="change part-row" class:active={currentChange === p.id} class:done={p.merged}
              onclick={() => { if (!justDragged) navigate({ name: 'change', id: p.id }) }} title="{p.id} · {p.headline}">
              <span class="num mono"><span class="n">{p.part}</span>{#if p.merged}<svg class="tick" width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2"
                stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2l2.2 2.2 4.8-5" /></svg>{/if}</span>
              <span class="title">{p.title || p.id}</span>
              {#if p.checkedOut}<span class="live" title="Checked out in every repo" aria-label="checked out"></span>{/if}
              <span class="dot {partState(p)}" role="img" aria-label={STATES[partState(p)]}></span>
            </button>
            {#if live}{@render quickSwitch(p)}{/if}
          </div>
        {/each}
      </div>
    {/if}
  </div>
{/snippet}

<nav>
  <div class="top" style="--wails-draggable: drag"></div>

  <div class="group">
    <button class="item" class:active={app.route.name === 'inbox'} onclick={() => navigate({ name: 'inbox' })}>
      <Icon name="inbox" />
      <span class="grow">Inbox</span>
      {#if reviewCount > 0}<span class="badge">{reviewCount}</span>{/if}
    </button>
    <button class="item" class:active={app.route.name === 'new'} onclick={() => navigate({ name: 'new' })}>
      <Icon name="plus" />
      <span class="grow">New change</span>
      <Kbd keys={keycaps(shortcutFor('newChange'))} />
    </button>
  </div>

  <div class="group changes grow-list">
    <div class="eyebrow label" id="my-changes">My changes</div>
    {#if app.changes.length > 4 || query}
      <input class="input search" type="search" bind:value={query} onkeydown={onSearchKey} placeholder="Filter changes"
        aria-label="Filter changes" spellcheck="false" />
    {/if}
    {#if query.trim()}
      <div class="list" role="list" aria-label="Matching changes">
        {#each matches as c (c.id)}
          <div class="change-wrap" role="listitem">
            <button class="change" class:active={app.route.name === 'change' && app.route.id === c.id}
              onclick={() => { navigate({ name: 'change', id: c.id }); query = '' }}>{@render rowBody(c, 99)}</button>
          </div>
        {:else}
          <p class="empty">No change matches “{query.trim()}”.</p>
        {/each}
      </div>
    {:else}
    <div class="list" role="list" aria-labelledby="my-changes" bind:this={listEl} class:dragging={drag?.moved}>
    {#each active as entry, i (entry.key)}
      <div class="change-wrap" role="listitem" class:placeholder={(drag?.moved && drag.id === entry.key) || landing?.id === entry.key}
        style:transform={shift(i)} onpointerdown={(e) => onPointerDown(e, entry.key, i)}>
        {#if entry.parts.length > 1}
          {@render stackBody(entry, slot(i), true, i)}
        {:else}
          {@const c = entry.parts[0]}
          <button
            class="change"
            data-change={c.id}
            class:active={currentChange === c.id}
            onclick={() => { if (!justDragged) navigate({ name: 'change', id: c.id }) }}
            onkeydown={(e) => onKey(e, entry.key, i)}
            title="Drag, or ⌥↑ ⌥↓, to reorder"
          >
            {@render rowBody(c, slot(i))}
          </button>
          {@render quickSwitch(c)}
        {/if}
      </div>
    {:else}
      {#if !landed.length}
        <p class="empty">No changes yet. <button class="link" onclick={() => navigate({ name: 'new' })}>Start one</button> to put several repos on one branch.</p>
      {/if}
    {/each}
    </div>
    {#if landed.length}
      <details class="landed" bind:open={landedOpen}>
        <summary class="eyebrow label">Landed · {landed.length}</summary>
        <div class="list" role="list">
          {#each landed as entry (entry.key)}
            <div class="change-wrap" role="listitem">
              {#if entry.parts.length > 1}
                {@render stackBody(entry, 99, true)}
              {:else}
                <button class="change" class:active={currentChange === entry.parts[0].id}
                  onclick={() => navigate({ name: 'change', id: entry.parts[0].id })}>{@render rowBody(entry.parts[0], 99)}</button>
              {/if}
            </div>
          {/each}
        </div>
      </details>
    {/if}
    {/if}
  </div>
  {#if (drag?.moved || landing) && active.find((e) => e.key === (drag?.id ?? landing?.id))}
    {@const entry = active.find((e) => e.key === (drag?.id ?? landing?.id))!}
    {@const at = drag?.moved ? cardAt(drag) : landing!}
    <div class="drag-card" class:landing={!drag?.moved} aria-hidden="true" inert
      style:width="{drag?.width ?? listEl?.querySelector('.change-wrap')?.getBoundingClientRect().width}px"
      style:transform="translate({at.left}px, {at.top}px)">
      {#if entry.parts.length > 1}
        {@render stackBody(entry, drag?.moved ? drag.to : active.indexOf(entry), false)}
      {:else}
        <div class="change">{@render rowBody(entry.parts[0], drag?.moved ? drag.to : active.indexOf(entry))}</div>
      {/if}
    </div>
  {/if}
  {#if prefs.install.phase === 'ready'}
    <button class="update" onclick={restartToUpdate} title={prefs.install.line || 'Quit and reopen on the new version'}>
      <Icon name="refresh" size={14} />Restart to update to {prefs.install.version}
    </button>
  {:else if prefs.install.phase === 'installing'}
    <div class="update busy" title={prefs.install.line} role="status">
      <Icon name="running" size={14} spin />Updating to {prefs.install.version}…
    </div>
  {:else if prefs.install.phase === 'failed'}
    <button class="update failed" onclick={() => navigate({ name: 'settings' })} title={prefs.install.line}>
      <Icon name="alert" size={14} />Update failed · details
    </button>
  {:else if prefs.update?.newer}
    <button class="update" onclick={installUpdate} title="Install it now; it takes effect when you restart">
      <Icon name="send" size={14} />Update to Tandem {prefs.update.version}
    </button>
  {/if}
  <div class="account">
    <button class="who" onclick={() => navigate({ name: prefs.account?.error ? 'setup' : 'settings' })} aria-label="Account and settings">
      <Avatar account={prefs.account} size={28} />
      <span class="who-text">
        {#if prefs.account && !prefs.account.error}
          <span class="who-name">{prefs.account.name || prefs.account.login}</span>
          <span class="who-login mono">@{prefs.account.login}</span>
        {:else}
          <span class="who-name">Not signed in</span>
          <span class="who-login warn">{prefs.account?.error ? 'finish setup' : 'checking gh…'}</span>
        {/if}
      </span>
    </button>
    <button
      class="icon-btn gear"
      class:active={app.route.name === 'settings'}
      onclick={() => navigate({ name: 'settings' })}
      aria-label="Settings"
      title="Settings ({keycaps(shortcutFor('settings')).join('')})"
    >
      <Icon name="settings" />
    </button>
  </div>
</nav>

<style>
  nav {
    width: 256px;
    flex-shrink: 0;
    height: 100%;
    background: var(--nav);
    border-right: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    gap: 20px;
    padding: 0 12px 16px;
    overflow: hidden;
  }
  /* The inset titlebar's height: room for the traffic lights, and the drag handle. */
  .top { height: 52px; flex-shrink: 0; margin: 0 -12px; }
  .group { display: flex; flex-direction: column; gap: 2px; }
  .label { padding: 0 10px 8px; }
  .item, .change {
    display: flex;
    border: 0;
    background: transparent;
    border-radius: 8px;
    text-align: left;
    cursor: pointer;
    color: var(--text);
  }
  .item { align-items: center; gap: 10px; min-height: 36px; padding: 0 10px; color: var(--text-2); }
  .item:hover, .change:hover { background: var(--panel); }
  .item.active, .change.active { background: var(--selected); color: var(--text); }
  .grow { flex: 1; }
  .badge {
    font-family: var(--mono);
    font-size: 12px;
    background: var(--accent);
    color: var(--on-accent);
    border-radius: 10px;
    padding: 0 7px;
  }
  .change { flex-direction: column; gap: 2px; padding: 9px 10px; width: 100%; }
  .list { display: flex; flex-direction: column; gap: 2px; }
  .change-wrap { position: relative; }
  .change-wrap { transition: transform 0.18s var(--ease-out); touch-action: none; }
  /* WebKit leaves rows unpainted mid-slide inside the scrolling list unless each has its own layer. */
  .list.dragging .change-wrap { will-change: transform; }
  .change-wrap.placeholder { visibility: hidden; }
  /* Only while a change is carried; the landing glide gets the normal cursor back. */
  :global(body:has(.drag-card:not(.landing))), :global(body:has(.drag-card:not(.landing)) *) { cursor: grabbing !important; }
  .drag-card {
    position: fixed; top: 0; left: 0; z-index: 50; pointer-events: none; border-radius: 8px; background: var(--raised);
    scale: 1.03; box-shadow: 0 0 0 1px var(--line-2), 0 14px 32px var(--shadow);
    transition: scale 0.15s var(--ease-out), box-shadow 0.15s var(--ease-out);
  }
  @starting-style { .drag-card { scale: 1; box-shadow: 0 0 0 1px var(--line-2); } }
  .drag-card .change { cursor: grabbing; background: transparent; }
  .drag-card.landing {
    scale: 1; box-shadow: 0 0 0 1px var(--line-2);
    transition: transform 0.18s var(--ease-out), scale 0.18s var(--ease-out), box-shadow 0.18s var(--ease-out);
  }
  .quick-switch {
    position: absolute; right: 6px; bottom: 7px; width: 26px; height: 26px;
    background: var(--raised); border: 1px solid var(--line-2); opacity: 0; transition: opacity 0.12s;
  }
  .change-wrap:hover > .quick-switch, .part-wrap:hover > .quick-switch, .quick-switch:focus-visible, .quick-switch.busy { opacity: 1; }
  .row { display: flex; justify-content: space-between; align-items: flex-start; gap: 8px; }
  /* A folded stack is one row like any change; only an open one frames its parts. */
  .stack.open { padding: 4px; border: 1px solid var(--line); border-radius: 10px; background: var(--raised); }
  .drag-card > .stack { border-color: transparent; }
  .stack-head { position: relative; display: flex; flex-direction: column; gap: 2px; padding: 9px 10px; border-radius: 8px; }
  /* Less the open frame's padding and border, so its ID stays in line with folded rows. */
  .stack.open > .stack-head { padding-left: 5px; }
  .stack-head:hover { background: var(--hover); }
  .stack-head.active { background: var(--selected); }
  .stack-head > :not(.stack-name) { pointer-events: none; }
  .stack-name { position: absolute; inset: 0; padding: 0; }
  .stack-head .stack-name, .stack-head .stack-name:hover { background: transparent; }
  .parts-toggle {
    position: relative; pointer-events: auto; flex-shrink: 0; display: inline-flex; align-items: center; gap: 2px;
    height: 20px; padding: 0 4px 0 7px; border: 1px solid var(--line-2); border-radius: 999px;
    background: var(--raised); color: var(--text-2); font: 500 12px/1 var(--sans); white-space: nowrap; cursor: pointer;
    transition: background 120ms ease, color 120ms ease, transform 160ms var(--ease-out);
  }
  .parts-toggle[aria-expanded='true'] { background: var(--hover); }
  .parts-toggle:active { transform: scale(0.96); }
  .parts-toggle .chevron { color: var(--muted); transition: transform 200ms var(--ease-out); }
  @media (hover: hover) and (pointer: fine) {
    .parts-toggle:hover { color: var(--text); border-color: var(--muted); }
  }
  @media (prefers-reduced-motion: reduce) {
    .change-wrap, .drag-card, .drag-card.landing, .parts-toggle, .parts-toggle .chevron { transition: none; }
    .parts-toggle:active { transform: none; }
  }
  .chevron.open { transform: rotate(180deg); }
  .segments { display: flex; gap: 3px; margin-top: 3px; }
  .seg { flex: 1; height: 4px; border-radius: 2px; }
  .seg, .dot { background: var(--line-2); }
  .seg.merged, .dot.merged { background: var(--ok); }
  .seg.open, .dot.open { background: var(--accent-text); }
  .seg.blocked, .dot.blocked { background: var(--warn); }
  .seg.failing, .dot.failing { background: var(--danger); }
  .parts { display: flex; flex-direction: column; gap: 2px; }
  .part-wrap { position: relative; }
  .part-row { flex-direction: row; align-items: center; gap: 10px; padding: 7px 8px 7px 10px; border-radius: 7px; }
  .part-row:hover { background: var(--hover); }
  .part-row.active { background: var(--selected); }
  .part-row .title { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .part-row.done .title { color: var(--muted); }
  .dot { flex-shrink: 0; width: 7px; height: 7px; border-radius: 50%; }
  .num { flex-shrink: 0; width: 16px; text-align: right; font-size: 12px; color: var(--muted); }
  .part-row.active .num { color: var(--accent-text); }
  .tick { display: none; }
  .merged-fold {
    align-self: flex-start; margin: 0 0 2px 22px; padding: 2px 6px;
    border: 0; border-radius: 6px; background: none; font-size: 12px; color: var(--muted); cursor: pointer;
  }
  .merged-fold:hover { color: var(--text); background: var(--hover); }
  .row > :global(kbd) { flex-shrink: 0; }
  .id { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--accent-text); }
  .status { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; }
  .part { display: inline-flex; align-items: center; gap: 4px; font-size: 12px; color: var(--text-2); white-space: nowrap; }
  .id-line { flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; }
  .live { flex-shrink: 0; width: 6px; height: 6px; border-radius: 3px; background: var(--ok); }
  .title { font-size: 14px; line-height: 1.3; }
  .headline { font-size: 12px; color: var(--muted); }
  .headline.warn { color: var(--warn-text); }
  .headline.ok { color: var(--ok-text); }
  .update {
    margin: 0 12px 10px; display: flex; align-items: center; gap: 8px; padding: 8px 10px; border-radius: 8px;
    background: var(--accent-bg); border: 1px solid var(--accent); color: var(--accent-text); font-size: 12.5px; cursor: pointer; text-align: left;
  }
  .update:hover { color: var(--link-hover); }
  .update.busy { cursor: default; }
  .update.failed { background: var(--warn-bg); border-color: var(--warn-border); color: var(--warn-text); }
  .empty .link { border: 0; background: none; padding: 0; font: inherit; color: var(--accent-text); cursor: pointer; }
  .empty { margin: 0; padding: 0 10px; font-size: 13px; color: var(--muted); line-height: 1.5; }
  .grow-list { flex: 1; min-height: 0; overflow-y: auto; }
  .search { margin: 0 4px 8px; height: 30px; font-size: 12.5px; }
  .landed { margin-top: 14px; }
  .landed summary { cursor: pointer; list-style: none; }
  .landed summary::-webkit-details-marker { display: none; }
  .landed summary::before { content: '▸ '; }
  .landed[open] summary::before { content: '▾ '; }
  .account {
    display: flex; align-items: center; gap: 4px; margin: 0 -12px -16px; padding: 10px 12px 12px;
    border-top: 1px solid var(--line); background: var(--nav);
  }
  .who {
    flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; padding: 6px 8px;
    border: 0; border-radius: 8px; background: transparent; color: var(--text); text-align: left; cursor: pointer;
  }
  .who:hover { background: var(--panel); }
  .who-text { display: flex; flex-direction: column; min-width: 0; line-height: 1.3; }
  .who-name, .who-login { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .who-name { font-size: 13px; font-weight: 500; }
  .who-login { font-size: 11.5px; color: var(--muted); }
  .gear { width: 34px; height: 34px; }
  .gear.active { background: var(--selected); color: var(--text); }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .update { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  /* An open stack is one card: its head, then its parts on a numbered rail under a rule. */
  /* Clear of the rows either side, whose 3px active shadow would run into its border. */
  :global(html[data-theme='brutal']) nav .stack.open {
    margin: 6px 0;
    padding: 0;
    border: 2px solid var(--line);
    border-radius: 8px;
    box-shadow: 4px 4px 0 var(--line);
  }
  /* Less the card's border, so its ID stays in line with folded rows. */
  :global(html[data-theme='brutal']) nav .stack.open > .stack-head {
    padding-left: 8px;
    border-radius: 6px 6px 0 0;
  }
  :global(html[data-theme='brutal']) nav .stack.open .segments {
    display: none;
  }
  :global(html[data-theme='brutal']) nav .stack.open .parts {
    gap: 8px;
    padding: 8px;
    border-top: 2px solid var(--line);
  }
  :global(html[data-theme='brutal']) nav .stack.open .merged-fold {
    margin: 0 0 -2px 42px;
  }
  :global(html[data-theme='brutal']) nav .stack.open .part-row {
    padding: 8px 10px;
    border-radius: 6px;
  }
  /* Inside the card, so no shadow of its own; static, so the rail can pass over its fill. */
  :global(html[data-theme='brutal']) nav .stack.open .part-row.active {
    position: static;
    box-shadow: inset 0 0 0 2px var(--line);
  }
  :global(html[data-theme='brutal']) nav .stack.open .part-row.active .title {
    font-weight: 600;
  }
  :global(html[data-theme='brutal']) nav .stack.open .num {
    position: relative;
    z-index: 1;
    display: grid;
    place-items: center;
    box-sizing: border-box;
    width: 22px;
    height: 22px;
    border: 2px solid var(--line);
    border-radius: 6px;
    background: var(--raised);
    color: var(--line);
    font-weight: 700;
  }
  :global(html[data-theme='brutal']) nav .stack.open .part-row.done .num {
    background: var(--ok-bg);
  }
  /* A merged part's marker shows a tick; its number stays for screen readers. */
  :global(html[data-theme='brutal']) nav .stack.open .part-row.done .num .n {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  :global(html[data-theme='brutal']) nav .stack.open .part-row.done .tick {
    display: block;
  }
  :global(html[data-theme='brutal']) nav .stack.open .part-row.active .num {
    background: var(--line);
    color: var(--raised);
  }
  /* The rail: each part joins its marker's centre to the next one's, across the 8px gap. */
  :global(html[data-theme='brutal']) nav .stack.open .part-wrap:not(:last-child)::after {
    content: '';
    position: absolute;
    top: 50%;
    left: 20px;
    width: 2px;
    height: calc(100% + 8px);
    background: var(--line);
    pointer-events: none;
  }
  /* Room for the active row's shadow inside the scrolling list, which clips its overflow. */
  :global(html[data-theme='brutal']) nav .grow-list {
    margin-right: -4px;
    padding: 0 4px 4px 0;
  }
  :global(html[data-theme='brutal']) nav .quick-switch {
    z-index: 2;
    right: 9px;
    bottom: 9px;
    width: 24px;
    height: 24px;
    border: 2px solid var(--line);
    border-radius: 6px;
    background: var(--raised);
    color: var(--line);
    box-shadow: 2px 2px 0 var(--line);
    transition: opacity 120ms, transform 120ms var(--ease-out), box-shadow 120ms var(--ease-out);
  }
  :global(html[data-theme='brutal']) nav .quick-switch:hover:not(:disabled) {
    background: var(--raised);
    box-shadow: 3px 3px 0 var(--line);
  }
  :global(html[data-theme='brutal']) nav .quick-switch:active:not(:disabled) {
    transform: translate(2px, 2px);
    box-shadow: none;
  }
  :global(html[data-theme='brutal']) nav .parts-toggle {
    height: 22px;
    padding: 0 4px 0 6px;
    border: 2px solid var(--line);
    border-radius: 6px;
    background: var(--raised);
    color: var(--text);
    font-weight: 700;
    box-shadow: 2px 2px 0 var(--line);
    transition: transform 120ms var(--ease-out), box-shadow 120ms var(--ease-out);
  }
  :global(html[data-theme='brutal']) nav .parts-toggle .chevron {
    color: var(--text);
  }
  :global(html[data-theme='brutal']) nav .parts-toggle:hover {
    border-color: var(--line);
    box-shadow: 3px 3px 0 var(--line);
  }
  :global(html[data-theme='brutal']) nav .parts-toggle:active {
    transform: translate(2px, 2px);
    box-shadow: none;
  }
  /* Pressed while its stack is open, but unshifted, so it stays in line with the ID. */
  :global(html[data-theme='brutal']) nav .parts-toggle[aria-expanded='true'] {
    background: var(--selected);
    box-shadow: none;
  }
  @media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
    :global(html[data-theme='brutal']) nav :is(.quick-switch, .parts-toggle):hover:not(:disabled, :active, [aria-expanded='true']) {
      transform: translate(-1px, -1px);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    :global(html[data-theme='brutal']) nav :is(.quick-switch, .parts-toggle) {
      transition: box-shadow 120ms ease;
    }
    :global(html[data-theme='brutal']) nav :is(.quick-switch, .parts-toggle):is(:hover, :active, [aria-expanded='true']):not(:disabled) {
      transform: none;
    }
  }
</style>
