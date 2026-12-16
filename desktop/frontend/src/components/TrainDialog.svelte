<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { scale } from 'svelte/transition'
  import { pop } from '@lib/motion'
  import { prefs } from '@lib/settings.svelte'
  import { api, errorText } from '@lib/api'
  import { app, fail } from '@lib/state.svelte'
  import type { ChangeView, TrainPlan } from '@lib/types'
  import Icon from './Icon.svelte'
  import Picker from './Picker.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  let plan = $state<TrainPlan | null>(null)
  let loading = $state(false)
  let method = $state<'squash' | 'merge' | 'rebase'>(untrack(() => prefs.settings.mergeMethod))

  const run = $derived(app.trains[view.id])
  const running = $derived(run?.running ?? false)
  const levels = $derived([...new Set((plan?.legs ?? []).map((l) => l.level))].sort((a, b) => a - b))
  const repins = $derived(view.edges.some((e) => e.kind === 'go'))

  // plan only reloads once a run ends, so live progress comes from the run's events.
  const merged = $derived(new Set([
    ...(plan?.legs ?? []).filter((l) => l.merged).map((l) => l.name),
    ...(run?.events ?? []).filter((e) => e.phase === 'merged' || e.phase === 'skipped').map((e) => e.leg),
  ]))
  const lastByLeg = $derived(new Map((run?.events ?? []).filter((e) => e.leg).map((e) => [e.leg, e])))
  const currentLevel = $derived(running ? [...(run?.events ?? [])].reverse().find((e) => e.leg)?.level : undefined)
  const steps = $derived.by(() => {
    const raw = levels.map((lvl) => {
      const legs = (plan?.legs ?? []).filter((l) => l.level === lvl)
      return { lvl, legs, done: legs.every((l) => merged.has(l.name)), blocked: legs.filter((l) => l.problems.length).length }
    })
    const next = raw.findIndex((s) => !s.done)
    return raw.map((s, i) => {
      const current = !s.done && (running && currentLevel !== undefined ? s.lvl === currentLevel : i === next)
      const state = s.done ? 'done' : s.blocked ? 'blocked' : current ? 'current' : 'waiting'
      const label = s.done ? 'Merged'
        : s.blocked ? `${s.blocked} blocked`
        : current ? (running ? (currentLevel === undefined ? 'Starting…' : 'Merging') : 'Next')
        : `Waiting on step ${i}`
      return { ...s, n: i + 1, current, state, label }
    })
  })
  const currentStep = $derived(steps.find((s) => s.current)?.n)


  async function load() {
    loading = true
    try {
      plan = await api.trainPlan(view.id)
    } catch (e) {
      fail(e)
    } finally {
      loading = false
    }
  }

  async function start() {
    app.trains[view.id] = { running: true, events: [], error: '' }
    try {
      await api.startTrain(view.id, method)
    } catch (e) {
      app.trains[view.id].error = errorText(e)
    } finally {
      app.trains[view.id].running = false
    }
  }

  // The train runs on without the dialog, so it can close mid-run and reopen.
  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') onclose()
  }

  onMount(load)
  let wasRunning = untrack(() => running)
  $effect(() => {
    if (wasRunning && !running) untrack(load)
    wasRunning = running
  })
</script>

<svelte:window onkeydown={onKey} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby="train-title">
  <header class="top">
    <h2 id="train-title">Merge train</h2>
    {#if plan}<span class="muted">{steps.length} step{steps.length === 1 ? '' : 's'} · stops if a step fails</span>{/if}
    <button class="icon-btn close" aria-label="Close" onclick={onclose}><Icon name="close" /></button>
  </header>

  <div class="body">
    {#if !plan}
      <p class="muted small">Reading each PR…</p>
    {:else}
      <ol class="steps">
        {#each steps as s (s.lvl)}
          <li class="step {s.state}">
            <div class="rail">
              <span class="mark mono">{#if s.done}<span class="pop" in:scale={pop()}><Icon name="check" size={14} /></span>{:else}{s.n}{/if}</span>
              <span class="line"></span>
            </div>
            <div class="content">
              <div class="step-head">
                <span class="step-n">Step {s.n}</span>
                <span class="state small">{s.label}</span>
              </div>
              {#each s.legs as l (l.repo)}
                {@const ev = lastByLeg.get(l.name)}
                <div class="leg">
                  <span class="mono name">{l.name}</span>
                  {#if l.pr}
                    <a href={l.url} class="mono pr" onclick={(e) => { e.preventDefault(); api.openURL(l.url) }}>#{l.pr}</a>
                  {/if}
                  {#if ev}
                    <span class="small muted note">{ev.phase} {ev.detail}</span>
                  {:else if l.problems.length}
                    <span class="small warn note">{l.problems.join(' · ')}</span>
                  {:else if merged.has(l.name)}
                    <span class="small muted note">already merged</span>
                  {:else}
                    <span class="small ok note">ready</span>
                  {/if}
                </div>
              {/each}
            </div>
          </li>
        {/each}
      </ol>
      {#if repins}
        <p class="muted small">After each step merges, the Go legs that depend on it are re-pinned to its merge commit and pushed, and they merge only once CI passes on that push.</p>
      {/if}
      {#if !running && !run?.events.length}
        <p class="muted small">Stopping part-way is safe: merged legs stay merged, and the next run carries on.</p>
      {/if}
    {/if}
    {#if run?.error}<pre class="error selectable">{run.error}</pre>{/if}
  </div>

  <footer class="foot">
    <span class="small">Merge with</span>
    <Picker bind:value={method} label="Merge method" placeholder="Squash" mono={false} up disabled={running}
            options={[{ value: 'squash', label: 'Squash' }, { value: 'merge', label: 'Merge' }, { value: 'rebase', label: 'Rebase' }]} />
    <span class="grow"></span>
    {#if running}
      <button class="btn" onclick={() => api.cancelTrain(view.id)}>Stop after this step</button>
      <button class="btn primary" disabled><Icon name="send" spin />{currentStep ? `Merging step ${currentStep}…` : 'Starting…'}</button>
    {:else}
      <button class="btn primary" disabled={loading || !plan || plan.blocked > 0 || plan.toMerge === 0} onclick={start}>
        <Icon name="send" />
        {#if !plan}Checking…{:else if plan.blocked > 0}{plan.blocked} blocked{:else if plan.toMerge === 0}All merged{:else}Merge {plan.toMerge} PR{plan.toMerge === 1 ? '' : 's'}{/if}
      </button>
    {/if}
  </footer>
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); z-index: 30; }
  .sheet {
    position: fixed; z-index: 31; top: 64px; left: 50%; transform: translateX(-50%); max-height: calc(100vh - 112px);
    width: min(760px, calc(100vw - 80px)); background: var(--panel); border: 1px solid var(--line-2);
    border-radius: 14px; display: flex; flex-direction: column; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; align-items: center; gap: 12px; padding: 16px 22px; border-bottom: 1px solid var(--line); }
  h2 { margin: 0; font-family: var(--display); font-weight: 700; font-size: 22px; }
  .close { margin-left: auto; }
  .small { font-size: 12px; }
  .grow { flex: 1; }
  .body { flex: 1; min-height: 0; overflow: auto; display: flex; flex-direction: column; gap: 12px; padding: 22px; }
  .body p { margin: 0; line-height: 1.5; }
  .steps { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
  .step { display: flex; gap: 16px; }
  .rail { display: flex; flex-direction: column; align-items: center; width: 28px; flex-shrink: 0; }
  .mark { width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center; font-size: 12px; background: var(--raised); color: var(--text-2); }
  .line { flex: 1; width: 2px; min-height: 16px; background: var(--line); }
  .step:last-child .line { visibility: hidden; }
  .done .mark { background: var(--ok-bg); color: var(--ok-text); }
  .current .mark { background: var(--accent); color: var(--on-accent); }
  .blocked .mark { background: var(--warn-bg); color: var(--warn-text); }
  .content { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 8px; padding-bottom: 18px; }
  .step-head { display: flex; align-items: center; gap: 10px; min-height: 28px; }
  .step-n { font-weight: 500; }
  .state { color: var(--muted); }
  .done .state { color: var(--ok-text); }
  .current .state { color: var(--accent-text); }
  .blocked .state { color: var(--warn-text); }
  .leg { display: flex; align-items: center; gap: 10px; padding: 9px 12px; border: 1px solid var(--line); border-radius: 10px; }
  .waiting .leg { color: var(--text-2); }
  .name { flex: 1; min-width: 0; font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pr { font-size: 13px; color: var(--accent-text); }
  .note { max-width: 50%; text-align: right; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .error { margin: 0; padding: 10px 12px; border-radius: 8px; background: var(--warn-bg); border: 1px solid var(--warn-border); color: var(--warn-text); font: 12px/1.6 var(--mono); white-space: pre-wrap; }
  .foot { display: flex; align-items: center; gap: 12px; padding: 14px 22px; border-top: 1px solid var(--line); }
  .foot > .small { color: var(--text-2); font-size: 13px; }
  .foot :global(.picker-trigger) { width: 130px; min-height: 34px; }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .error { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .mark {
    border: 2px solid var(--line); border-radius: 6px; background: var(--panel);
    font-weight: 700; color: var(--line);
  }
  :global(html[data-theme='brutal']) .done .mark { background: var(--ok-bg); }
  :global(html[data-theme='brutal']) .blocked .mark { background: var(--warn-bg); color: var(--line); }
  :global(html[data-theme='brutal']) .current .mark { background: var(--selected); color: var(--line); box-shadow: 2px 2px 0 var(--line); }
  :global(html[data-theme='brutal']) .line { width: 0; background: none; border-left: 2px dashed var(--line); }
  :global(html[data-theme='brutal']) .done .line { border-left-style: solid; }
  :global(html[data-theme='brutal']) .leg { border: 2px solid var(--line); border-radius: 6px; }
</style>
