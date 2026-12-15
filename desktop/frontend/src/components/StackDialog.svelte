<script lang="ts">
  import { untrack } from 'svelte'
  import { api } from '@lib/api'
  import { fail, log, navigate } from '@lib/state.svelte'
  import type { ChangeView, StartItem } from '@lib/types'
  import Icon from './Icon.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  const below = $derived(view.stack?.length ? view.stack : [{ id: view.id, title: view.title, branch: view.branch }])
  let name = $state('')
  let selected = $state<string[]>(untrack(() => view.legs.map((l) => l.repo)))
  let starting = $state(false)
  let results = $state<StartItem[] | null>(null)
  let input = $state<HTMLInputElement>()

  untrack(() => api.nextPartName(view.id)).then((n) => {
    if (name) return
    name = n
    // Leave the cursor on the number, the part most often changed.
    queueMicrotask(() => input?.setSelectionRange(n.lastIndexOf('-') + 1, n.length))
  }).catch(fail)

  async function start() {
    const id = name.trim()
    if (!id || !selected.length || starting) return
    starting = true
    try {
      const res = await api.start(id, view.title, selected, view.worktrees, '', view.id)
      for (const r of res) log(id, `Stacked ${r.repo} on ${view.id}: ${r.message}`, r.ok ? 'ok' : 'warn')
      if (res.every((r) => r.ok)) {
        onclose()
        navigate({ name: 'change', id })
      } else {
        results = res
      }
    } catch (e) {
      fail(e)
    } finally {
      starting = false
    }
  }

  function toggle(repo: string) {
    selected = selected.includes(repo) ? selected.filter((r) => r !== repo) : [...selected, repo]
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && !starting) onclose()
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="scrim" role="presentation" onclick={() => !starting && onclose()}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby="stack-title">
  <div class="top">
    <div class="heading">
      <div class="muted small ellipsis">{view.title || view.id}</div>
      <h2 id="stack-title">{results ? 'Some repos need a look' : 'Stack a part'}</h2>
    </div>
    <button class="icon-btn" aria-label="Close" disabled={starting} onclick={onclose}><Icon name="close" /></button>
  </div>

  {#if results}
    <div class="body">
      {#each results as r (r.repo)}
        <div class="result">
          {#if r.ok}<Icon name="check" color="var(--ok)" />{:else}<Icon name="x" color="var(--warn)" />{/if}
          <span class="mono">{r.repo}</span>
          <span class="small selectable" class:warn={!r.ok} class:muted={r.ok}>{r.message}</span>
        </div>
      {/each}
    </div>
    <div class="foot">
      <span></span>
      <div class="buttons">
        <button class="btn" onclick={onclose}>Close</button>
        <button class="btn primary" onclick={() => { onclose(); navigate({ name: 'change', id: name.trim() }) }}>Open part</button>
      </div>
    </div>
  {:else}
    <form class="body" onsubmit={(e) => { e.preventDefault(); start() }}>
      <ol class="parts" aria-label="Stack, top first">
        <li class="part new">
          <span class="num mono">{below.length + 1}</span>
          <!-- svelte-ignore a11y_autofocus -->
          <input class="input mono" bind:this={input} bind:value={name} aria-label="New part's branch" spellcheck="false" autofocus />
        </li>
        {#each [...below].reverse() as p, i (p.id)}
          <li class="part">
            <span class="num mono">{below.length - i}</span>
            <span class="mono ellipsis" title={p.branch}>{p.branch}</span>
            {#if p.id === view.id}<span class="tag">this change</span>{/if}
          </li>
        {/each}
      </ol>
      <p class="muted small">Cut from the part below and PR'd into it. Once that merges, this part moves onto main by itself.</p>

      <fieldset class="repos">
        <legend class="eyebrow">Repos</legend>
        {#each view.legs as l (l.repo)}
          <label class="repo">
            <input type="checkbox" checked={selected.includes(l.repo)} onchange={() => toggle(l.repo)} />
            <span class="mono ellipsis">{l.repo}</span>
          </label>
        {/each}
      </fieldset>
    </form>
    <div class="foot">
      <span class="muted small">{selected.length} of {view.legs.length} repos · others can be added later</span>
      <div class="buttons">
        <button class="btn" disabled={starting} onclick={onclose}>Cancel</button>
        <button class="btn primary" disabled={!name.trim() || !selected.length || starting} onclick={start}>
          <Icon name="plus" spin={starting} />Stack part
        </button>
      </div>
    </div>
  {/if}
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); z-index: 30; }
  .sheet {
    position: fixed; z-index: 31; top: 56px; left: 50%; transform: translateX(-50%); max-height: calc(100vh - 96px);
    width: min(520px, calc(100vw - 80px)); background: var(--bg); border: 1px solid var(--line-2);
    border-radius: 16px; display: flex; flex-direction: column; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; padding: 20px 20px 0 24px; }
  .heading { min-width: 0; }
  h2 { margin: 2px 0 0; font-family: var(--display); font-weight: 700; font-size: 22px; }
  .small { font-size: 12px; }
  .ellipsis { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .body { min-height: 0; overflow: auto; display: flex; flex-direction: column; gap: 12px; padding: 16px 24px 20px; margin: 0; }
  .body p { margin: 0; line-height: 1.5; }

  .parts { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
  .part {
    position: relative; display: flex; align-items: center; gap: 12px; min-height: 36px; font-size: 13px; color: var(--text-2);
  }
  .part + .part { margin-top: 6px; }
  /* The rail joining each part to the one it sits on. */
  .part:not(:last-child)::after {
    content: ''; position: absolute; left: 11px; top: calc(50% + 12px); height: calc(100% - 18px); width: 2px;
    background: var(--line-2); border-radius: 1px;
  }
  .num {
    flex-shrink: 0; width: 24px; height: 24px; display: grid; place-items: center; border-radius: 50%;
    font-size: 11px; background: var(--panel); border: 1px solid var(--line-2);
  }
  .new .num { background: var(--accent); border-color: var(--accent); color: var(--on-accent); }
  .new .input { flex: 1; min-width: 0; }
  .tag { flex-shrink: 0; font-size: 11px; color: var(--muted); border: 1px solid var(--line); border-radius: 999px; padding: 1px 8px; }

  .repos { border: 0; margin: 4px 0 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  .repos legend { padding: 0; margin-bottom: 6px; }
  .repo {
    display: flex; align-items: center; gap: 10px; font-size: 13px; padding: 7px 10px; margin: 0 -10px; border-radius: 8px; cursor: pointer;
  }
  @media (hover: hover) and (pointer: fine) {
    .repo:hover { background: var(--hover); }
  }
  .repo input { accent-color: var(--accent); margin: 0; flex-shrink: 0; }

  .result { display: grid; grid-template-columns: 16px auto; gap: 4px 10px; align-items: center; font-size: 13px; padding: 10px 12px; background: var(--panel); border: 1px solid var(--line); border-radius: 10px; }
  .result span:last-child { grid-column: 2; }
  .foot { display: flex; justify-content: space-between; align-items: center; gap: 16px; padding: 14px 20px 18px 24px; border-top: 1px solid var(--line); }
  .foot > .muted { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .buttons { display: flex; gap: 8px; flex-shrink: 0; }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .num { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .tag { border: 2px solid var(--line); border-radius: 4px; padding: 1px 7px; background: var(--selected); color: var(--line); font-weight: 700; }
</style>
