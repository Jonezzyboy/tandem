<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '@lib/api'
  import { editorLabel } from '@lib/settings.svelte'
  import { diffRows, fingerprint, groupByDir } from '@lib/diff'
  import { fail } from '@lib/state.svelte'
  import type { ChangeView, FileDiff, LegDiff } from '@lib/types'
  import Icon from './Icon.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  interface Entry { key: string; leg: string; file: FileDiff; print: string }
  // A unit is one row in the file list: a file, or a folder of files grouped together.
  interface Unit { key: string; leg: string; folder: boolean; name: string; dir: string; files: Entry[] }

  const storeKey = () => `tandem.viewed.${view.id}`
  const GROUP_KEY = 'tandem.diffGroupByFolder'
  let legs = $state<LegDiff[] | null>(null)
  let viewed = $state<Record<string, string>>({})
  let selected = $state('')
  let grouped = $state(false)

  const entries = $derived<Entry[]>((legs ?? []).flatMap((l) => l.files.map((file) => ({
    key: `${l.leg}\u0000${file.path}`, leg: l.leg, file,
    print: fingerprint(file.patch || `${file.added}/${file.deleted}`),
  }))))
  const isViewed = (e: Entry) => viewed[e.key] === e.print
  const fileUnit = (e: Entry): Unit => ({
    key: e.key, leg: e.leg, folder: false, name: e.file.path.split('/').pop() ?? '', dir: e.file.path.split('/').slice(0, -1).join('/'), files: [e],
  })
  const units = $derived<Unit[]>((legs ?? []).flatMap((l) => {
    const files = entries.filter((e) => e.leg === l.leg)
    if (!grouped) return files.map(fileUnit)
    return groupByDir(files, (e) => e.file.path).flatMap(({ dir, items }) => items.length > 1
      ? [{ key: `${l.leg}\u0000${dir}/`, leg: l.leg, folder: true, name: dir ? `${dir}/` : '(top level)', dir, files: items }]
      : items.map(fileUnit))
  }))
  const unitViewed = (u: Unit) => u.files.every(isViewed)
  const sum = (u: Unit, k: 'added' | 'deleted') => u.files.reduce((n, e) => n + e.file[k], 0)
  const viewedCount = $derived(entries.filter(isViewed).length)
  const added = $derived(entries.reduce((n, e) => n + e.file.added, 0))
  const deleted = $derived(entries.reduce((n, e) => n + e.file.deleted, 0))
  const levels = $derived([...new Set((legs ?? []).map((l) => l.level))].sort((a, b) => a - b))
  const step = (level: number) => levels.indexOf(level) + 1
  const current = $derived(units.find((u) => u.key === selected))
  const signs = { add: '+', del: '−', ctx: '', hunk: '', note: '' }

  onMount(() => {
    try { viewed = JSON.parse(localStorage.getItem(storeKey()) ?? '{}') } catch {}
    try { grouped = localStorage.getItem(GROUP_KEY) === '1' } catch {}
    api.changeDiff(view.id).then((d) => {
      legs = d
      selected = (units.find((u) => !unitViewed(u)) ?? units[0])?.key ?? ''
    }).catch((e) => { fail(e); onclose() })
  })

  function setViewed(files: Entry[], on: boolean) {
    // Only files still in the change are kept, so the store can't grow without bound.
    const next: Record<string, string> = {}
    for (const x of entries) if (files.includes(x) ? on : isViewed(x)) next[x.key] = x.print
    viewed = next
    try { localStorage.setItem(storeKey(), JSON.stringify(next)) } catch {}
    if (on && current && unitViewed(current)) {
      const i = units.indexOf(current)
      const after = [...units.slice(i + 1), ...units.slice(0, i)].find((u) => !unitViewed(u))
      if (after) selected = after.key
    }
  }

  function toggleGrouped() {
    const first = current?.files[0]
    grouped = !grouped
    try { localStorage.setItem(GROUP_KEY, grouped ? '1' : '0') } catch {}
    const u = first && units.find((u) => u.files.includes(first))
    if (u) selected = u.key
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
        <span class="small progress" class:all={entries.length > 0 && viewedCount === entries.length}>
          <span class="viewed-bar" aria-hidden="true"><span style:transform="scaleX({entries.length ? viewedCount / entries.length : 0})"></span></span>
          <span><span class="mono">{viewedCount}</span> of <span class="mono">{entries.length}</span> viewed</span>
        </span>
        <span class="small muted"><span class="mono ok">+{added}</span> <span class="mono warn">−{deleted}</span> · {legs.length} {legs.length === 1 ? 'leg' : 'legs'}</span>
      {/if}
      <button class="icon-btn" aria-label="Close" onclick={onclose}><Icon name="close" /></button>
    </div>
  </div>
  {#if !legs}
    <p class="muted small loading"><Icon name="running" size={14} spin />Reading each leg's commits…</p>
  {:else}
    <div class="body">
      <nav class="files" aria-label="Changed files">
        <label class="small group-toggle" title="Fold folders with several changed files into one row"><input type="checkbox" checked={grouped} onchange={toggleGrouped} />Group by folder</label>
        {#each legs as l (l.leg)}
          <div class="leg">
            <div class="eyebrow leg-name">{step(l.level)} · {l.leg}</div>
            {#if l.error}
              <p class="small warn">{l.error}</p>
            {:else if !l.files.length}
              <p class="small muted">no commits on {view.legs.find((x) => x.name === l.leg)?.branch ?? view.branch} yet</p>
            {/if}
            {#each units.filter((u) => u.leg === l.leg) as u (u.key)}
              <div class="file" class:current={u.key === selected} class:done={unitViewed(u)}>
                <input type="checkbox" checked={unitViewed(u)} onchange={() => setViewed(u.files, !unitViewed(u))} aria-label="Viewed {u.folder ? u.name : u.files[0].file.path}" />
                <button class="file-btn mono" class:folder={u.folder} onclick={() => (selected = u.key)} title={u.folder ? u.files.map((e) => e.file.path).join('\n') : u.files[0].file.path}>
                  {#if u.folder}<Icon name="folder" size={12} />{/if}<span class="base">{u.name}</span><span class="dir" class:count={u.folder}>{u.folder ? `${u.files.length} files` : u.dir}</span>
                </button>
                <span class="delta mono">+{sum(u, 'added')} −{sum(u, 'deleted')}</span>
              </div>
            {/each}
          </div>
        {/each}
      </nav>
      <section class="pane" aria-label="Diff">
        {#if current}
          {#each current.files as e (e.key)}
            {@const rows = diffRows(e.file.patch)}
            <div class="pane-head">
              <span class="mono path selectable">{e.leg} / {e.file.path}</span>
              <span class="small muted">merges at step {step(legs.find((l) => l.leg === e.leg)?.level ?? 0)}</span>
              <span class="spacer"></span>
              <button class="btn small" title="Open in {editorLabel(view.legs.find((l) => l.name === e.leg)?.lang ?? '')}" onclick={() => open(e)}>Open</button>
              <label class="small viewed"><input type="checkbox" checked={isViewed(e)} onchange={() => setViewed([e], !isViewed(e))} />Viewed</label>
            </div>
            {#if e.file.binary}
              <p class="muted small">Binary file.</p>
            {:else if e.file.tooLarge}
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
          {/each}
        {:else}
          <p class="muted small">No committed changes yet.</p>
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
  .progress { display: flex; align-items: center; gap: 8px; color: var(--text-2); }
  .progress.all { color: var(--ok-text); }
  .viewed-bar { width: 96px; height: 6px; border-radius: 3px; background: var(--line); overflow: hidden; }
  .viewed-bar > span { display: block; height: 100%; background: var(--ok); transform-origin: left; transition: transform 300ms var(--ease-out); }
  .group-toggle { display: flex; align-items: center; gap: 8px; padding: 0 8px; color: var(--text-2); }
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
  .dir.count { flex: none; }
  .folder { overflow: hidden; }
  .folder .base { flex-shrink: 1; min-width: 0; }
  .folder :global(svg) { flex: none; align-self: center; }
  .file.done .file-btn { color: var(--muted); }
  .delta { flex: none; color: var(--muted); font-size: 11.5px; }
  .pane { flex: 1; min-width: 0; overflow: auto; padding: 14px 18px; display: flex; flex-direction: column; gap: 12px; }
  .pane-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .path { font-size: 13px; overflow-wrap: anywhere; }
  .spacer { flex: 1; }
  .viewed { display: flex; align-items: center; gap: 6px; color: var(--text-2); }
  .viewed input { margin: 0; }
  .pane p { margin: 0; }
  @media (prefers-reduced-motion: reduce) {
    .viewed-bar > span { transition: none; }
  }
  .code { flex: none; border: 1px solid var(--line); border-radius: 8px; background: var(--log-bg); font-size: 12.5px; line-height: 20px; overflow-x: auto; }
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
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .body { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .code { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .viewed-bar {
    height: 10px;
    border: 2px solid var(--line);
    border-radius: 0;
    background: #fff;
  }
</style>
