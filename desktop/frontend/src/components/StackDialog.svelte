<script lang="ts">
  import { untrack } from 'svelte'
  import { api } from '@lib/api'
  import { fail, log, navigate } from '@lib/state.svelte'
  import type { ChangeView, StartItem } from '@lib/types'
  import Icon from './Icon.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  let name = $state('')
  let selected = $state<string[]>(untrack(() => view.legs.map((l) => l.repo)))
  let starting = $state(false)
  let results = $state<StartItem[] | null>(null)
  let created = $state('')

  untrack(() => api.nextPartName(view.id)).then((n) => { name ||= n }).catch(fail)

  async function start() {
    starting = true
    const id = name.trim()
    try {
      results = await api.start(id, view.title, selected, view.worktrees, '', view.id)
      created = id
      for (const r of results) log(id, `Stacked ${r.repo} on ${view.id}: ${r.message}`, r.ok ? 'ok' : 'warn')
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
    <div>
      <div class="mono muted small">{view.id} / stack a part</div>
      <h2 id="stack-title">{results ? 'Part stacked' : 'Stack a part on this change'}</h2>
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
      <button class="btn" onclick={onclose}>Close</button>
      <button class="btn primary" onclick={() => { onclose(); navigate({ name: 'change', id: created }) }}>Open {created}</button>
    </div>
  {:else}
    <div class="body">
      <p class="muted small">The part's branch is cut from <span class="mono">{view.branch}</span> and its PRs target it. Once {view.id}'s PR in a repo merges, the part moves onto that repo's base by itself.</p>
      <label class="field">
        <span class="eyebrow">Branch</span>
        <input class="input mono" bind:value={name} aria-label="Part branch" />
      </label>
      <div class="field">
        <span class="eyebrow">Repos</span>
        {#each view.legs as l (l.repo)}
          <label class="repo">
            <input type="checkbox" checked={selected.includes(l.repo)} onchange={() => toggle(l.repo)} />
            <span class="mono">{l.repo}</span>
          </label>
        {/each}
      </div>
    </div>
    <div class="foot">
      <span class="muted small">{selected.length ? selected.join(', ') : 'Nothing picked yet'}</span>
      <button class="btn primary" disabled={!name.trim() || selected.length === 0 || starting} onclick={start}>
        <Icon name="plus" spin={starting} />Stack {name.trim() || 'part'}
      </button>
    </div>
  {/if}
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); }
  .sheet {
    position: fixed; top: 56px; left: 50%; transform: translateX(-50%); max-height: calc(100vh - 96px);
    width: min(560px, calc(100vw - 80px)); background: var(--bg); border: 1px solid var(--line-2);
    border-radius: 16px; display: flex; flex-direction: column; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; justify-content: space-between; align-items: flex-start; padding: 22px 24px 0; }
  h2 { margin: 4px 0 0; font-family: var(--display); font-weight: 700; font-size: 24px; }
  .small { font-size: 12px; }
  .body { min-height: 0; overflow: auto; display: flex; flex-direction: column; gap: 14px; padding: 16px 24px; }
  .body p { margin: 0; line-height: 1.5; }
  .field { display: flex; flex-direction: column; gap: 6px; }
  .repo { display: flex; align-items: center; gap: 8px; font-size: 13px; padding: 6px 0; }
  .result { display: grid; grid-template-columns: 16px auto; gap: 4px 10px; align-items: center; font-size: 13px; padding: 10px 12px; background: var(--panel); border: 1px solid var(--line); border-radius: 10px; }
  .result span:last-child { grid-column: 2; }
  .foot { display: flex; justify-content: space-between; align-items: center; gap: 16px; padding: 14px 24px 20px; border-top: 1px solid var(--line); }
  .foot .muted { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
