<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '@lib/api'
  import { diffRows, fingerprint } from '@lib/diff'
  import { fail } from '@lib/state.svelte'
  import type { ChangeView, FileDiff, LegDiff } from '@lib/types'
  import Icon from './Icon.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  interface Entry { key: string; leg: string; file: FileDiff; print: string }

  const storeKey = () => `tandem.viewed.${view.id}`
  let legs = $state<LegDiff[] | null>(null)
  let viewed = $state<Record<string, string>>({})
  let selected = $state('')

  const entries = $derived<Entry[]>((legs ?? []).flatMap((l) => l.files.map((file) => ({
    key: `${l.leg}\u0000${file.path}`, leg: l.leg, file,
    print: fingerprint(file.patch || `${file.added}/${file.deleted}`),
  }))))
  const isViewed = (e: Entry) => viewed[e.key] === e.print
  const viewedCount = $derived(entries.filter(isViewed).length)
  const added = $derived(entries.reduce((n, e) => n + e.file.added, 0))
  const deleted = $derived(entries.reduce((n, e) => n + e.file.deleted, 0))
  const levels = $derived([...new Set((legs ?? []).map((l) => l.level))].sort((a, b) => a - b))
  const step = (level: number) => levels.indexOf(level) + 1
  const current = $derived(entries.find((e) => e.key === selected))
  const rows = $derived(current ? diffRows(current.file.patch) : [])
  const signs = { add: '+', del: '−', ctx: '', hunk: '', note: '' }

  onMount(() => {
    try { viewed = JSON.parse(localStorage.getItem(storeKey()) ?? '{}') } catch {}
    api.changeDiff(view.id).then((d) => {
      legs = d
      selected = (entries.find((e) => !isViewed(e)) ?? entries[0])?.key ?? ''
    }).catch((e) => { fail(e); onclose() })
  })

  function toggle(e: Entry) {
    const was = isViewed(e)
    // Only files still in the change are kept, so the store can't grow without bound.
    const next: Record<string, string> = {}
    for (const x of entries) if (x.key === e.key ? !was : isViewed(x)) next[x.key] = x.print
    viewed = next
    try { localStorage.setItem(storeKey(), JSON.stringify(next)) } catch {}
    if (!was && e.key === selected) {
      const i = entries.indexOf(e)
      const after = [...entries.slice(i + 1), ...entries.slice(0, i)].find((x) => !isViewed(x))
      if (after) selected = after.key
    }
  }

  function open(e: Entry) {
    const dir = view.legs.find((l) => l.name === e.leg)?.dir
    if (dir) api.openEditor(`${dir}/${e.file.path}`).catch(fail)
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') onclose()
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby="diff-title">
  <div class="top">
    <div>
      <div class="mono muted small">{view.id} / review</div>
      <h2 id="diff-title">Review the change</h2>
    </div>
    <div class="top-end">
      {#if legs}
        <span class="small muted">{viewedCount} of {entries.length} files viewed · <span class="ok">+{added}</span> <span class="warn">−{deleted}</span> across {legs.length} {legs.length === 1 ? 'leg' : 'legs'}</span>
      {/if}
      <button class="icon-btn" aria-label="Close" onclick={onclose}><Icon name="close" /></button>
    </div>
  </div>
  {#if !legs}
    <p class="muted small loading"><Icon name="running" size={14} spin />Reading each leg's commits…</p>
  {:else}
    <div class="body">
      <nav class="files" aria-label="Changed files">
        {#each legs as l (l.leg)}
          <div class="leg">
            <div class="eyebrow leg-name">{step(l.level)} · {l.leg}</div>
            {#if l.error}
              <p class="small warn">{l.error}</p>
            {:else if !l.files.length}
              <p class="small muted">no commits on {view.branch} yet</p>
            {/if}
            {#each entries.filter((e) => e.leg === l.leg) as e (e.key)}
              <div class="file" class:current={e.key === selected} class:done={isViewed(e)}>
                <input type="checkbox" checked={isViewed(e)} onchange={() => toggle(e)} aria-label="Viewed {e.file.path}" />
                <button class="file-btn mono" onclick={() => (selected = e.key)} title={e.file.path}><span class="base">{e.file.path.split('/').pop()}</span><span class="dir">{e.file.path.split('/').slice(0, -1).join('/')}</span></button>
                <span class="delta mono">+{e.file.added} −{e.file.deleted}</span>
              </div>
            {/each}
          </div>
        {/each}
      </nav>
      <section class="pane" aria-label="Diff">
        {#if current}
          <div class="pane-head">
            <span class="mono path selectable">{current.leg} / {current.file.path}</span>
            <span class="small muted">merges at step {step(legs.find((l) => l.leg === current.leg)?.level ?? 0)}</span>
            <span class="spacer"></span>
            <button class="btn small" onclick={() => open(current)}>Open</button>
            <label class="small viewed"><input type="checkbox" checked={isViewed(current)} onchange={() => toggle(current)} />Viewed</label>
          </div>
          {#if current.file.binary}
            <p class="muted small">Binary file.</p>
          {:else if current.file.tooLarge}
            <p class="muted small">Too large to show here: open it in your editor.</p>
          {:else if !rows.length}
            <p class="muted small">Renamed or mode change only.</p>
          {:else}
            <div class="code mono selectable">
              {#each rows as r, i (i)}
                <div class="row {r.kind}"><span class="num">{r.line ?? ''}</span><span class="sign">{signs[r.kind]}</span><span class="text">{r.text}</span></div>
              {/each}
            </div>
          {/if}
        {:else}
          <p class="muted small">No committed changes on {view.branch} yet.</p>
        {/if}
      </section>
    </div>
  {/if}
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); z-index: 30; }
  .sheet {
    position: fixed; inset: 5vh 4vw; z-index: 31; display: flex; flex-direction: column; gap: 14px; padding: 22px 24px;
    background: var(--bg); border: 1px solid var(--line-2); border-radius: 16px; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; }
  .top-end { display: flex; align-items: center; gap: 12px; }
  h2 { margin: 4px 0 0; font-family: var(--display); font-weight: 700; font-size: 24px; }
  .small { font-size: 12.5px; }
  .loading { display: flex; align-items: center; gap: 8px; margin: 0; }
  .body { flex: 1; min-height: 0; display: flex; gap: 0; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
  .files { width: 300px; flex: none; overflow: auto; padding: 12px 8px; border-right: 1px solid var(--line); background: var(--panel); display: flex; flex-direction: column; gap: 14px; }
  .leg { display: flex; flex-direction: column; gap: 2px; }
  .leg-name { padding: 0 8px 4px; }
  .leg p { margin: 0; padding: 0 8px; }
  .file { display: flex; align-items: center; gap: 8px; padding: 3px 8px; border-radius: 6px; font-size: 12px; }
  .file.current { background: var(--selected); }
  .file input { margin: 0; flex: none; }
  .file-btn { flex: 1; min-width: 0; display: flex; gap: 8px; align-items: baseline; white-space: nowrap; text-align: left; background: none; border: 0; padding: 2px 0; color: var(--text); font-size: 12px; cursor: pointer; }
  .base { flex: none; max-width: 100%; overflow: hidden; text-overflow: ellipsis; }
  .dir { min-width: 0; overflow: hidden; text-overflow: ellipsis; color: var(--muted); font-size: 11px; }
  .file.done .file-btn { color: var(--muted); }
  .delta { flex: none; color: var(--muted); font-size: 11.5px; }
  .pane { flex: 1; min-width: 0; overflow: auto; padding: 14px 18px; display: flex; flex-direction: column; gap: 12px; }
  .pane-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .path { font-size: 13px; overflow-wrap: anywhere; }
  .spacer { flex: 1; }
  .viewed { display: flex; align-items: center; gap: 6px; color: var(--text-2); }
  .viewed input { margin: 0; }
  .pane p { margin: 0; }
  .code { border: 1px solid var(--line); border-radius: 8px; background: var(--log-bg); font-size: 12.5px; line-height: 20px; overflow-x: auto; }
  .row { display: flex; padding: 0 12px; white-space: pre; min-width: max-content; }
  .row.add { background: var(--ok-bg); }
  .row.del { background: var(--warn-bg); }
  .row.hunk, .row.note { color: var(--muted); background: var(--panel); }
  .num { width: 44px; flex: none; color: var(--muted); user-select: none; -webkit-user-select: none; }
  .sign { width: 16px; flex: none; user-select: none; -webkit-user-select: none; }
  .add .sign { color: var(--ok); }
  .del .sign { color: var(--warn); }
  .text { color: var(--text); }
  .hunk .text, .note .text { color: var(--muted); }
</style>
