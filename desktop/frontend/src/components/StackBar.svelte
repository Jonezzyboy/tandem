<script lang="ts">
  import { app, navigate } from '@lib/state.svelte'
  import type { StackEntry } from '@lib/types'
  import Menu from './Menu.svelte'
  import Icon from './Icon.svelte'

  let { stack, current, onnext }: { stack: StackEntry[]; current: string; onnext?: () => void } = $props()

  const at = $derived(Math.max(0, stack.findIndex((p) => p.id === current)))
  const parts = $derived(stack.map((p, i) => {
    const s = app.changes.find((c) => c.id === p.id)
    const state = p.id === current ? 'current' : s?.merged ? 'merged' : s?.failing ? 'failing' : 'open'
    return { ...p, n: i + 1, state, text: s?.merged ? 'Merged' : s?.headline || '—', dot: s?.failing ? 'failing' : s?.tone ?? 'muted' }
  }))
  // Up to 4 parts show all; more fold to the first, the current one's neighbours and the last.
  const shown = $derived.by(() => {
    if (parts.length <= 4) return parts.map((p) => ({ part: p, gap: false }))
    const keep = [...new Set([0, at - 1, at, at + 1, parts.length - 1])].filter((i) => i >= 0 && i < parts.length).sort((a, b) => a - b)
    return keep.map((i, k) => ({ part: parts[i], gap: k > 0 && i - keep[k - 1] > 1 }))
  })
  const go = (id: string) => id !== current && navigate({ name: 'change', id })
</script>

<ol class="squares" aria-label="Stack parts">
  {#each shown as { part: p, gap } (p.id)}
    {#if gap}<li class="gap muted" aria-hidden="true">…</li>{/if}
    <li>
      <button class="sq mono {p.state}" aria-current={p.state === 'current' ? 'page' : undefined} onclick={() => go(p.id)}
        aria-label="Part {p.n}: {p.title || p.branch}, {p.text}" title="{p.branch}{p.title ? ` · ${p.title}` : ''} · {p.text}"><span class="n">{p.n}</span>{#if p.state === 'merged'}<svg class="tick" width="12" height="12"
          viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.5 6.2l2.2 2.2 4.8-5" /></svg>{/if}</button>
    </li>
  {/each}
</ol>
{#if parts.length > 4}
  <Menu label="Parts of the stack" triggerClass="btn small" align="start">
    {#snippet trigger()}Part {at + 1} of {parts.length}<span class="caret"><Icon name="chevron-down" size={14} /></span>{/snippet}
    {#snippet children(close)}
      {#each parts as p (p.id)}
        <button role="menuitem" class="part" aria-current={p.state === 'current' ? 'page' : undefined} onclick={() => { close(); go(p.id) }}>
          <span class="mono muted n">{p.n}</span>
          <span class="label">{p.title || p.branch}</span>
          <span class="dot {p.dot}" aria-hidden="true"></span>
          <span class="hint state">{p.text}</span>
        </button>
      {/each}
    {/snippet}
  </Menu>
{:else}
  <span class="muted of">Part {at + 1} of {parts.length}</span>
{/if}
{#if onnext}
  <button class="btn small next" onclick={onnext} title="Stack the next part on top of this one"><Icon name="plus" size={13} />Next part</button>
{/if}

<style>
  .caret { display: inline-flex; color: var(--muted); margin-right: -4px; }
  .squares { display: flex; align-items: center; gap: 6px; list-style: none; margin: 0; padding: 0; }
  .squares li { display: flex; }
  .gap { padding: 0 2px; }
  .sq {
    width: 26px; height: 26px; display: grid; place-items: center; padding: 0; border: 0; border-radius: 7px;
    font-size: 12px; background: var(--hover); color: var(--text-2); cursor: pointer;
    transition: transform 160ms var(--ease-out);
  }
  .sq:active:not(.current) { transform: scale(0.94); }
  .sq.merged { background: var(--ok-bg); color: var(--ok-text); }
  .sq.failing { background: var(--warn-bg); color: var(--warn-text); }
  .sq.current { background: var(--accent); color: var(--on-accent); cursor: default; }
  @media (hover: hover) and (pointer: fine) {
    .sq:not(.current):hover { box-shadow: inset 0 0 0 1px var(--line-2); }
  }
  .of { margin-left: 4px; }
  .next { margin-left: 4px; }
  .part { min-width: 360px; }
  .part[aria-current='page'] { background: var(--selected); }
  .n { width: 18px; font-size: 12px; }
  .state { width: 120px; overflow: hidden; text-overflow: ellipsis; }
  .dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; background: var(--muted); }
  .dot.ok { background: var(--ok); }
  .dot.warn { background: var(--warn); }
  .dot.failing { background: var(--danger); }

  .tick { display: none; }

  /* Neo-brutal: the sidebar's part markers; merged shows a tick, the current part is solid. */
  :global(html[data-theme='brutal']) .squares { gap: 8px; }
  :global(html[data-theme='brutal']) .sq {
    position: relative; box-sizing: border-box; width: 22px; height: 22px;
    border: 2px solid var(--line); border-radius: 6px; background: var(--raised); color: var(--line); font-weight: 700;
    transition: transform 120ms var(--ease-out), box-shadow 120ms var(--ease-out);
  }
  :global(html[data-theme='brutal']) .sq.merged { background: var(--ok-bg); }
  :global(html[data-theme='brutal']) .sq.merged .n { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  :global(html[data-theme='brutal']) .sq.merged .tick { display: block; }
  :global(html[data-theme='brutal']) .sq.failing { background: var(--warn-bg); }
  :global(html[data-theme='brutal']) .sq.current { background: var(--line); color: var(--raised); }
  @media (hover: hover) and (pointer: fine) {
    :global(html[data-theme='brutal']) .sq:not(.current):hover { transform: translate(-1px, -1px); box-shadow: 2px 2px 0 var(--line); }
  }
  :global(html[data-theme='brutal']) .sq:active:not(.current) { transform: none; box-shadow: none; }
  @media (prefers-reduced-motion: reduce) {
    :global(html[data-theme='brutal']) .sq { transition: box-shadow 120ms ease; }
    :global(html[data-theme='brutal']) .sq:is(:hover, :active) { transform: none; }
  }
</style>
