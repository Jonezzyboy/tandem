<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '@lib/api'
  import { fail, log } from '@lib/state.svelte'
  import type { ChangeView, ImpactConsumer, LegImpact } from '@lib/types'
  import Icon from './Icon.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  let legs = $state<LegImpact[] | null>(null)
  let adding = $state('')
  let added = $state<string[]>([])

  const pkgName = (pkg: string) => pkg.split('/').pop()

  onMount(() => {
    api.apiImpact(view.id).then((d) => (legs = d)).catch((e) => { fail(e); onclose() })
  })

  async function add(c: ImpactConsumer) {
    adding = c.repo
    try {
      for (const r of await api.addRepos(view.id, [c.repo])) {
        log(view.id, `Added ${r.repo}: ${r.message}`, r.ok ? 'ok' : 'warn')
        if (r.ok) added = [...added, c.repo]
      }
    } catch (e) {
      fail(e)
    } finally {
      adding = ''
    }
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && !adding) onclose()
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="scrim" role="presentation" onclick={() => !adding && onclose()}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby="impact-title">
  <div class="top">
    <div>
      <div class="mono muted small">{view.id} / API impact</div>
      <h2 id="impact-title">What this change breaks elsewhere</h2>
    </div>
    <button class="icon-btn" aria-label="Close" disabled={!!adding} onclick={onclose}><Icon name="close" /></button>
  </div>
  <p class="muted lead">Exported Go declarations each leg's branch removes or changes, and the repos in your code folders that still use them.</p>
  {#if !legs}
    <p class="muted small loading"><Icon name="running" size={14} spin />Comparing each leg's Go API and searching the repos that depend on it…</p>
  {:else if !legs.length}
    <p class="small ok">No leg removes or changes an exported Go declaration.</p>
  {:else}
    {#each legs as l (l.leg)}
      <section class="leg">
        <div class="leg-head">
          <span class="mono strong">{l.leg}</span>
          {#if l.error}
            <span class="small warn">{l.error}</span>
          {:else}
            <span class="small warn">{l.changes.length} removed or changed</span>
          {/if}
        </div>
        {#if l.changes.length}
          <ul class="changes">
            {#each l.changes as c (c.pkg + c.name)}
              <li>
                <span class="mono">{pkgName(c.pkg)}.{c.name}</span>
                <span class="small" class:warn={!c.after} class:muted={!!c.after}>{c.after ? 'changed' : 'removed'}</span>
                {#if c.after}<div class="mono sig selectable">{c.before} → {c.after}</div>{/if}
              </li>
            {/each}
          </ul>
          <div class="eyebrow">Still used · {l.checked} {l.checked === 1 ? 'repo requires' : 'repos require'} this module</div>
          {#if !l.consumers.length}
            <p class="small ok">No uses found in your code folders.</p>
          {:else}
            <ul class="consumers">
              {#each l.consumers as c (c.repo)}
                <li>
                  <div class="consumer-head">
                    <span class="mono strong">{c.repo}</span>
                    <span class="small muted">{c.uses.length}{c.uses.length === 20 ? '+' : ''} {c.uses.length === 1 ? 'use' : 'uses'}</span>
                    <span class="spacer"></span>
                    {#if c.inChange || added.includes(c.repo)}
                      <span class="small ok">in this change</span>
                    {:else}
                      <button class="btn small primary" disabled={!!adding} onclick={() => add(c)}>{adding === c.repo ? 'Adding…' : 'Add to change'}</button>
                    {/if}
                  </div>
                  <ul class="uses">
                    {#each c.uses as u (u.file + u.line)}
                      <li>
                        <button class="link mono" onclick={() => api.openEditor(`${c.dir}/${u.file}`).catch(fail)} title="Open in your editor">{u.file}:{u.line}</button>
                        <span class="mono muted use-text">{u.text}</span>
                      </li>
                    {/each}
                  </ul>
                </li>
              {/each}
            </ul>
          {/if}
        {/if}
      </section>
    {/each}
  {/if}
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); z-index: 30; }
  .sheet {
    position: fixed; top: 8vh; left: 50%; transform: translateX(-50%); z-index: 31; width: min(820px, calc(100vw - 48px));
    max-height: 84vh; overflow: auto; display: flex; flex-direction: column; gap: 16px; padding: 22px 24px;
    background: var(--bg); border: 1px solid var(--line-2); border-radius: 16px; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; justify-content: space-between; align-items: flex-start; }
  h2 { margin: 4px 0 0; font-family: var(--display); font-weight: 700; font-size: 24px; }
  .small { font-size: 12.5px; }
  .lead { margin: 0; font-size: 13.5px; line-height: 1.55; }
  .loading { display: flex; align-items: center; gap: 8px; margin: 0; }
  p { margin: 0; }
  .leg { display: flex; flex-direction: column; gap: 10px; padding: 14px 16px; border: 1px solid var(--line); border-radius: 12px; background: var(--panel); }
  .leg-head, .consumer-head { display: flex; gap: 12px; align-items: baseline; }
  .strong { font-weight: 500; }
  .spacer { flex: 1; }
  ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
  .changes { gap: 6px; font-size: 13px; }
  .changes li { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: baseline; }
  .sig { width: 100%; font-size: 12px; color: var(--text-2); overflow-wrap: anywhere; }
  .consumers { gap: 8px; }
  .consumers > li { padding: 10px 12px; border: 1px solid var(--line); border-radius: 10px; background: var(--bg); display: flex; flex-direction: column; gap: 6px; }
  .uses { gap: 2px; font-size: 12px; }
  .uses li { display: flex; gap: 10px; align-items: baseline; min-width: 0; }
  .link { flex: none; border: 0; background: none; padding: 0; color: var(--accent-text); font-size: 12px; cursor: pointer; }
  .link:hover { color: var(--link-hover); text-decoration: underline; }
  .use-text { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .consumers > li { border: 2px solid var(--line); }
</style>
