<script module lang="ts">
  // Typed replies by change, kept when the dialog closes or the page changes.
  const drafts = new Map<string, Record<string, string>>()
</script>

<script lang="ts">
  import { onDestroy, onMount, untrack } from 'svelte'
  import { api } from '@lib/api'
  import { fail, log, openLink } from '@lib/state.svelte'
  import { ago } from '@lib/format'
  import { renderMarkdown } from '@lib/markdown'
  import type { ChangeView, LegThreads, ResolveReason, ReviewThread } from '@lib/types'
  import Icon from './Icon.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  let legs = $state<LegThreads[] | null>(null)
  let showResolved = $state(false)
  let replies = $state<Record<string, string>>(untrack(() => drafts.get(view.id) ?? {}))
  onDestroy(() => {
    const kept = Object.fromEntries(Object.entries(replies).filter(([, r]) => r?.trim()))
    if (Object.keys(kept).length) drafts.set(view.id, kept)
    else drafts.delete(view.id)
  })
  let reasons = $state<Record<string, ResolveReason>>({})
  let busy = $state<Record<string, boolean>>({})
  const anyBusy = $derived(Object.values(busy).some(Boolean))
  // Escape and a stray click keep a typed reply; the close button still closes.
  const drafting = $derived(Object.values(replies).some((r) => r?.trim()))

  const REASONS: { value: ResolveReason; label: string }[] = [
    { value: 'ADDRESSED', label: 'Addressed' },
    { value: 'WONT_FIX', label: "Won't fix" },
    { value: 'INVALID', label: 'Incorrect' },
  ]

  const load = () => api.reviewThreads(view.id).then((d) => (legs = d))
  onMount(() => load().catch((e) => { fail(e); onclose() }))

  const withPR = $derived((legs ?? []).filter((l) => l.pr || l.error))
  const prCount = $derived(withPR.filter((l) => l.pr).length)
  const noPR = $derived((legs ?? []).filter((l) => !l.pr && !l.error).map((l) => l.leg))
  const unresolved = $derived(withPR.reduce((n, l) => n + l.threads.filter((t) => !t.resolved).length, 0))
  const resolved = $derived(withPR.reduce((n, l) => n + l.threads.filter((t) => t.resolved).length, 0))
  const shown = (l: LegThreads) => l.threads.filter((t) => showResolved || !t.resolved)
  function legState(l: LegThreads): { text: string; tone: string } {
    if (l.error) return { text: l.error, tone: 'warn' }
    const open = l.threads.filter((t) => !t.resolved).length
    if (open) return { text: `${open} unresolved`, tone: 'warn' }
    return { text: l.threads.length ? 'all resolved' : 'no threads', tone: 'ok' }
  }

  // The commented line is the hunk's last; a few above it give the context.
  const hunkTail = (h: string) => h.split('\n').slice(-3).join('\n')

  async function act(l: LegThreads, t: ReviewThread, resolve: boolean) {
    busy[t.id] = true
    try {
      await api.replyThread(view.id, l.leg, t.id, replies[t.id] ?? '', resolve ? (reasons[t.id] ?? 'ADDRESSED') : '')
      replies[t.id] = ''
      await load()
    } catch (e) {
      fail(e)
    } finally {
      busy[t.id] = false
    }
  }

  async function raise(l: LegThreads, t: ReviewThread) {
    const first = t.comments[0]
    busy[t.id] = true
    try {
      const key = await api.raiseThread(view.id, l.leg, { threadId: t.id, path: t.path, line: t.line, author: first.author, body: first.body, url: first.url })
      log(view.id, `${l.leg}: raised ${first.author}'s comment as ${key}`, 'ok')
      await load()
    } catch (e) {
      fail(e)
    } finally {
      busy[t.id] = false
    }
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && !anyBusy && !drafting) onclose()
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="scrim" role="presentation" onclick={() => !anyBusy && !drafting && onclose()}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby="threads-title">
  <div class="top">
    <div>
      <div class="mono muted small">{view.id} / Review threads</div>
      <h2 id="threads-title">Review threads</h2>
    </div>
    <button class="icon-btn" aria-label="Close" disabled={anyBusy} onclick={onclose}><Icon name="close" /></button>
  </div>
  {#if !legs}
    <p class="muted small loading"><Icon name="running" size={14} spin />Reading the review threads on each PR…</p>
  {:else if !withPR.length}
    <p class="muted small">No leg has a PR yet.</p>
  {:else}
    <div class="summary">
      <span class="small" class:muted={!unresolved} class:ok={!unresolved}>
        {unresolved ? `${unresolved} unresolved` : 'Nothing unresolved'} across {prCount} {prCount === 1 ? 'PR' : 'PRs'}
      </span>
      {#if resolved}
        <button class="btn small" onclick={() => (showResolved = !showResolved)}>{showResolved ? 'Hide' : 'Show'} resolved ({resolved})</button>
      {/if}
    </div>
    <div class="leg-list">
    {#each withPR as l (l.leg)}
      {@const list = shown(l)}
      {@const st = legState(l)}
      <section class="leg" aria-label={l.leg}>
        <div class="leg-head">
          <span class="mono strong repo">{l.leg}</span>
          {#if l.pr}<a href={l.url} class="small title" title={l.title} onclick={openLink}><span class="mono num">#{l.pr}</span> {l.title}</a>{/if}
          <span class="spacer"></span>
          <span class="small state {st.tone}" class:selectable={!!l.error}>{#if st.tone === 'ok'}<Icon name="tick" size={12} />{/if}{st.text}</span>
        </div>
        {#each list as t (t.id)}
          {@const first = t.comments[0]}
          <article class="thread" class:done={t.resolved}>
            <div class="meta small">
              <span class="strong">{first?.author}</span>
              <span class="mono muted">{t.path}{t.line ? `:${t.line}` : ''}</span>
              {#if t.outdated}<span class="tag">outdated</span>{/if}
              {#if t.resolved}<span class="tag">resolved</span>{/if}
              <span class="spacer"></span>
              {#if first}<a href={first.url} class="muted" onclick={openLink}>{ago(first.at)}</a>{/if}
            </div>
            {#if first?.diffHunk}<pre class="hunk mono">{hunkTail(first.diffHunk)}</pre>{/if}
            {#each t.comments as c, i (c.url)}
              {#if i}<div class="reply-meta small"><span class="strong">{c.author}</span> <span class="muted">{ago(c.at)}</span></div>{/if}
              <div class="md prose selectable" role="presentation" onclick={openLink}>{@html renderMarkdown(c.body)}</div>
            {/each}
            {#if !t.resolved && (t.canReply || t.canResolve)}
              <div class="actions">
                {#if t.canReply}
                  <input class="input grow" placeholder="Reply…" bind:value={replies[t.id]} disabled={busy[t.id]}
                    onkeydown={(e) => { if (e.key === 'Enter' && replies[t.id]?.trim()) act(l, t, false) }} />
                  <button class="btn small" disabled={busy[t.id] || !replies[t.id]?.trim()} onclick={() => act(l, t, false)}>Reply</button>
                {/if}
                {#if t.canResolve}
                  <select class="input reason" aria-label="Resolve as" bind:value={reasons[t.id]} disabled={busy[t.id]}>
                    {#each REASONS as r (r.value)}<option value={r.value}>{r.label}</option>{/each}
                  </select>
                  <button class="btn small primary" disabled={busy[t.id]} onclick={() => act(l, t, true)}>
                    {replies[t.id]?.trim() ? 'Reply and resolve' : 'Resolve'}
                  </button>
                {/if}
                {#if view.ticket && t.canReply && t.canResolve}
                  <button class="btn small" disabled={busy[t.id]} onclick={() => raise(l, t)}
                    title="File it as a Bug in Jira, reply with the key and resolve as won't fix">Raise in Jira</button>
                {/if}
              </div>
            {/if}
          </article>
        {/each}
      </section>
    {/each}
    </div>
    {#if noPR.length}<p class="small muted">No PR yet: {noPR.join(', ')}</p>{/if}
  {/if}
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); z-index: 30; }
  .sheet {
    position: fixed; top: 6vh; left: 50%; transform: translateX(-50%); z-index: 31; width: min(900px, calc(100vw - 48px));
    max-height: 88vh; overflow: auto; display: flex; flex-direction: column; gap: 14px; padding: 22px 24px;
    background: var(--bg); border: 1px solid var(--line-2); border-radius: 16px; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; justify-content: space-between; align-items: flex-start; }
  h2 { margin: 4px 0 0; font-family: var(--display); font-weight: 700; font-size: 24px; }
  .small { font-size: 12.5px; }
  .loading { display: flex; align-items: center; gap: 8px; margin: 0; }
  p { margin: 0; }
  .summary { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
  .leg-list { border: 1px solid var(--line); border-radius: 12px; background: var(--panel); overflow: hidden; flex-shrink: 0; }
  .leg { display: flex; flex-direction: column; gap: 10px; padding: 12px 16px; }
  .leg + .leg { border-top: 1px solid var(--line); }
  .leg-head { display: flex; gap: 12px; align-items: baseline; min-width: 0; }
  .repo { flex: none; white-space: nowrap; }
  .title { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-2); text-decoration: none; }
  .title:hover { color: var(--link-hover); }
  .num { color: var(--accent-text); }
  .state { flex: none; display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
  .state.warn { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .strong { font-weight: 500; }
  .spacer { flex: 1; }
  .thread { display: flex; flex-direction: column; gap: 8px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 10px; background: var(--bg); }
  .thread.done { opacity: 0.7; }
  .meta { display: flex; gap: 10px; align-items: baseline; min-width: 0; }
  .meta .mono { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meta .strong { flex: none; white-space: nowrap; }
  .tag { padding: 1px 6px; border-radius: 5px; background: var(--raised); color: var(--muted); font-size: 11px; }
  .hunk { margin: 0; padding: 8px 10px; border-radius: 6px; background: var(--log-bg); border: 1px solid var(--line); font-size: 12px; color: var(--text-2); white-space: pre; overflow-x: auto; }
  .reply-meta { margin-top: 4px; padding-top: 8px; border-top: 1px solid var(--line); }
  .md { font-size: 13.5px; line-height: 1.55; overflow-wrap: anywhere; }
  .actions { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .grow { flex: 1; min-width: 200px; }
  .reason { width: auto; }
  /* Review threads: one outlined list, each PR's threads as flat outlined cards inside it. */
  :global(html[data-theme='brutal']) .leg-list {
    border: 2px solid var(--line);
    border-radius: 8px;
    box-shadow: 4px 4px 0 var(--line);
  }
  :global(html[data-theme='brutal']) .leg-list > .leg + .leg {
    border-top: 2px solid var(--line);
  }
  :global(html[data-theme='brutal']) :is(.thread, .thread > .hunk) {
    border: 2px solid var(--line);
    border-radius: 6px;
  }
</style>
