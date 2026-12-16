<script lang="ts">
  import { onDestroy, onMount, untrack } from 'svelte'
  import { fly } from 'svelte/transition'
  import { enter } from '@lib/motion'
  import { api } from '@lib/api'
  import { fail, log } from '@lib/state.svelte'
  import { prefs } from '@lib/settings.svelte'
  import { bareTitle, slackMessage } from '@lib/format'
  import type { ChangeView, PRPreview, PRRequest } from '@lib/types'
  import CopySlack from './CopySlack.svelte'
  import Icon from './Icon.svelte'
  import MarkdownEditor from './MarkdownEditor.svelte'
  import ReviewerPicker from './ReviewerPicker.svelte'

  let { view, onclose, ticketKey = '' }: { view: ChangeView; onclose: () => void; ticketKey?: string } = $props()

  // The form is seeded once; background refreshes of view must not overwrite typing.
  let title = $state(untrack(() => view.title))
  let body = $state(untrack(() => view.body))
  let reviewers = $state(untrack(() => (view.reviewers ?? []).join(', ')))
  let draft = $state(untrack(() => prefs.settings.draftPRs))
  const hasDrafts = $derived(view.legs.some((l) => l.pr?.draft && l.pr.state === 'OPEN'))
  let ready = $state(untrack(() => hasDrafts))
  let forceWithLease = $state(false)
  let preview = $state<PRPreview | null>(null)
  let planning = $state(false)
  let publishing = $state(false)
  let done = $state<PRPreview | null>(null)

  const acting = $derived((preview?.items ?? []).filter((i) => i.action !== 'skip' && !i.error))
  const creating = $derived(acting.filter((i) => i.action === 'create').length)

  function request(): PRRequest {
    return {
      title,
      body,
      reviewers: reviewers.split(',').map((r) => r.trim()).filter(Boolean),
      draft,
      ready,
      forceWithLease,
    }
  }

  let planSeq = 0
  async function plan() {
    const seq = ++planSeq
    planning = true
    try {
      const p = await api.planPRs(view.id, request())
      if (seq === planSeq) preview = p
    } catch (e) {
      if (seq === planSeq) fail(e)
    } finally {
      if (seq === planSeq) planning = false
    }
  }

  async function publish() {
    publishing = true
    try {
      done = await api.publishPRs(view.id, request())
      api.discardDraft(view.id).catch(fail)
      for (const it of done.items) {
        if (it.error) log(view.id, `${it.name}: ${it.error}`, 'warn')
        else if (it.action !== 'skip' && it.url) log(view.id, `${it.name}: ${it.action === 'create' ? 'opened' : it.ready ? 'ready for review' : 'updated'} ${it.url}`, 'ok')
      }
    } catch (e) {
      fail(e)
    } finally {
      publishing = false
    }
  }

  // Unpublished text is kept per change, so closing the composer loses nothing.
  let draftLoaded = $state(false)
  const original = untrack(() => ({ title: view.title, body: view.body, reviewers: (view.reviewers ?? []).join(', ') }))
  const edited = $derived(title !== original.title || body !== original.body || reviewers !== original.reviewers)

  onMount(async () => {
    const d = await api.draft(view.id).catch(() => null)
    if (d) ({ title, body, reviewers } = d)
    draftLoaded = true
    plan()
  })

  let saveTimer: ReturnType<typeof setTimeout> | undefined
  let pendingSave: (() => Promise<void>) | null = null
  function flushSave() {
    clearTimeout(saveTimer)
    const save = pendingSave
    pendingSave = null
    save?.().catch(fail)
  }
  $effect(() => {
    if (!draftLoaded) return
    if (done) {
      clearTimeout(saveTimer)
      pendingSave = null
      return
    }
    const d = { title, body, reviewers }
    const changed = edited
    pendingSave = () => (changed ? api.saveDraft(view.id, d) : api.discardDraft(view.id))
    clearTimeout(saveTimer)
    saveTimer = setTimeout(flushSave, 400)
  })
  // Closing straight after typing still saves what was typed.
  onDestroy(flushSave)

  let drafting = $state(false)
  // A second click replaces text already written.
  let confirmReplace = $state(false)
  async function draftFromCommits() {
    if (body.trim() && body !== original.body && !confirmReplace) {
      confirmReplace = true
      setTimeout(() => (confirmReplace = false), 4000)
      return
    }
    confirmReplace = false
    drafting = true
    try {
      body = await api.draftDescription(view.id)
    } catch (e) {
      fail(e)
    } finally {
      drafting = false
    }
  }

  function revert() {
    ;({ title, body, reviewers } = original)
  }

  // Every PR of the change, including legs this publish skipped.
  const slackText = $derived(done ? slackMessage(ticketKey || view.titlePrefix, title, done.items) : '')

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && !publishing) onclose()
  }

  const sharedStep = $derived(new Set((preview?.items ?? []).map((i) => i.level)).size < (preview?.items.length ?? 0))
  const readying = $derived(acting.filter((i) => i.action === 'update' && i.ready).length)
  const updating = $derived(acting.length - creating - readying)
  const plural = (n: number) => (n === 1 ? '' : 's')
  // Only the first phrase names the PRs: "Mark 2 PRs ready, update 1".
  const publishLabel = $derived.by(() => {
    const phrases = ([[creating, 'open', ''], [readying, 'mark', ' ready'], [updating, 'update', '']] as const).filter(([n]) => n)
    if (!phrases.length) return 'Nothing to publish'
    const text = phrases.map(([n, verb, tail], i) => `${verb} ${n}${i ? '' : ` PR${plural(n)}`}${tail}`).join(', ')
    return text[0].toUpperCase() + text.slice(1)
  })
  const prNumber = (url: string) => url.split('/').pop()
</script>

<svelte:window onkeydown={onKey} />

<div class="scrim" role="presentation" onclick={() => !publishing && onclose()}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby="composer-title">
  <header class="top">
    <h2 id="composer-title">{done ? 'Published' : readying && !creating ? 'Mark PRs ready' : 'Publish PRs'}</h2>
    <span class="muted">{ticketKey || view.titlePrefix} · {view.legs.length} repo{plural(view.legs.length)}</span>
    <button class="icon-btn close" aria-label="Close" disabled={publishing} onclick={onclose}><Icon name="close" /></button>
  </header>

  {#if done}
    <div class="results">
      {#each done.items as it, i (it.repo)}
        <div class="result" in:fly|global={enter(i * 40)}>
          {#if it.error}<Icon name="x" color="var(--warn)" />{:else if it.url}<Icon name="check" color="var(--ok)" />{:else}<Icon name="clock" color="var(--muted)" />{/if}
          <span class="mono name">{it.repo}</span>
          {#if it.error}
            <span class="warn small selectable">{it.error}</span>
          {:else if it.url}
            <a href={it.url} class="mono small" onclick={(e) => { e.preventDefault(); api.openURL(it.url) }}>{it.url}</a>
          {:else}
            <span class="muted small">{it.note}</span>
          {/if}
        </div>
      {/each}
      {#if slackText}
        <div class="slack">
          <span class="eyebrow">Post in Slack</span>
          <pre class="mono small selectable">{slackText}</pre>
        </div>
      {/if}
    </div>
    <footer class="foot">
      {#if slackText}<CopySlack text={slackText} primary />{/if}
      <button class="btn" onclick={onclose}>Done</button>
    </footer>
  {:else}
    <div class="body">
      <div class="form">
        <div class="field">
          <label for="pr-title">Title</label>
          <div class="input prefixed">
            <span class="mono muted">{view.titlePrefix}:</span>
            <input id="pr-title"
                   bind:value={() => bareTitle(title, view.titlePrefix), (v) => { if (v !== bareTitle(title, view.titlePrefix)) title = v }}
                   placeholder="What this change does" />
          </div>
        </div>
        <div class="field grow">
          <div class="label-row">
            <label for="pr-body">Description</label>
            <span class="muted small label-tools">
              <span>Shared across every PR{#if edited} · draft saved · <button class="link" onclick={revert}>Revert</button>{/if}</span>
              <button class="link" disabled={drafting} onclick={draftFromCommits}
                      title="Fill in from the Jira ticket and each repo's commits">{drafting ? 'Drafting…' : confirmReplace ? 'Replace the description?' : 'Draft from commits'}</button>
            </span>
          </div>
          <MarkdownEditor id="pr-body" bind:value={body} placeholder="What was wrong, what changed, how it was verified" />
        </div>
        <div class="field">
          <label for="pr-reviewers">Reviewers</label>
          <ReviewerPicker id="pr-reviewers" changeId={view.id} bind:value={reviewers} />
        </div>
      </div>

      <div class="plan">
        <div class="plan-head">
          <span class="eyebrow">What happens · in merge order</span>
          <button class="icon-btn" aria-label="Re-check plan" title="Re-check" onclick={plan}>
            <Icon name="refresh" spin={planning} />
          </button>
        </div>
        {#if !preview}
          <p class="muted small">Reading each leg…</p>
        {:else}
          {#each preview.items as it (it.repo)}
            <div class="item" class:skip={it.action === 'skip'}>
              <div class="row">
                <span class="mono repo">{it.repo}</span>
                {#if it.error}
                  <span class="pill blocked">Blocked</span>
                {:else if it.action === 'create'}
                  <span class="pill open">Open PR</span>
                {:else if it.action === 'update' && it.ready}
                  <span class="pill open" title="The draft is marked ready for review">Mark ready #{prNumber(it.url)}</span>
                {:else if it.action === 'update'}
                  <span class="pill">Update #{prNumber(it.url)}</span>
                {:else}
                  <span class="pill skip">Skip</span>
                {/if}
              </div>
              {#if it.error}
                <div class="small warn selectable">{it.error}</div>
              {:else}
                <div class="small muted">{it.note}</div>
                {#if it.dirty && it.action !== 'skip'}<div class="small warn">{it.dirty} uncommitted files will be left out</div>{/if}
              {/if}
            </div>
          {/each}
          {#if sharedStep}<p class="muted small">Repos sharing a step can merge in either order.</p>{/if}
        {/if}
      </div>
    </div>
    <footer class="foot">
      {#if !preview || creating}
        <label class="toggle"><input type="checkbox" bind:checked={draft} onchange={plan} />Open new PRs as drafts</label>
      {/if}
      {#if hasDrafts}
        <label class="toggle"><input type="checkbox" bind:checked={ready} onchange={plan} />Mark drafts ready</label>
      {/if}
      <label class="toggle" title="Needed after Sync rebased a branch that was already pushed">
        <input type="checkbox" bind:checked={forceWithLease} />Push with --force-with-lease
      </label>
      <span class="grow"></span>
      <button class="btn" disabled={publishing} onclick={onclose}>Cancel</button>
      <button class="btn primary"
              title="Pushes each leg with commits, opens missing PRs, then refreshes the Related PRs block"
              disabled={publishing || planning || acting.length === 0}
              onclick={publish}><Icon name="send" spin={publishing} />{publishLabel}</button>
    </footer>
  {/if}
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); z-index: 30; }
  .sheet {
    position: fixed; z-index: 31; top: 48px; bottom: 32px; left: 50%; transform: translateX(-50%);
    width: min(1000px, calc(100vw - 80px)); background: var(--panel); border: 1px solid var(--line-2);
    border-radius: 14px; display: flex; flex-direction: column; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; align-items: center; gap: 12px; padding: 16px 22px; border-bottom: 1px solid var(--line); }
  h2 { margin: 0; font-family: var(--display); font-weight: 700; font-size: 22px; }
  .close { margin-left: auto; }
  .small { font-size: 12px; }
  .grow { flex: 1; }
  .body { flex: 1; min-height: 0; display: grid; grid-template-columns: minmax(0, 1fr) 380px; }
  .form, .plan { display: flex; flex-direction: column; min-height: 0; padding: 20px 22px; }
  .form { gap: 16px; border-right: 1px solid var(--line); }
  .field.grow { min-height: 0; }
  .prefixed { display: flex; align-items: center; gap: 8px; }
  .prefixed:focus-within { outline: 2px solid var(--accent); outline-offset: -1px; border-color: transparent; }
  .prefixed .mono { font-size: 13px; flex-shrink: 0; }
  .prefixed input { flex: 1; min-width: 0; align-self: stretch; border: 0; background: transparent; outline: none; }
  .label-row { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; }
  .label-tools { display: flex; gap: 14px; align-items: baseline; }
  .link { border: 0; background: none; padding: 0; font: inherit; color: var(--accent-text); cursor: pointer; }
  .plan { gap: 10px; overflow: auto; }
  .plan p { margin: 0; }
  .plan-head { display: flex; justify-content: space-between; align-items: center; }
  .item { display: flex; flex-direction: column; gap: 4px; padding: 10px 12px; border: 1px solid var(--line); border-radius: 10px; }
  .item.skip { opacity: 0.7; }
  .row { display: flex; align-items: center; gap: 10px; }
  .repo { flex: 1; min-width: 0; font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pill { flex-shrink: 0; padding: 2px 8px; border-radius: 6px; font-size: 12px; background: var(--raised); color: var(--text-2); }
  .pill.open { background: var(--accent-bg); color: var(--accent-text); }
  .pill.blocked { background: var(--warn-bg); color: var(--warn-text); }
  .pill.skip { background: transparent; color: var(--muted); }
  .foot { display: flex; align-items: center; gap: 16px; padding: 14px 22px; border-top: 1px solid var(--line); }
  .toggle { display: flex; gap: 8px; align-items: center; font-size: 13px; color: var(--text-2); cursor: pointer; }
  .results { flex: 1; min-height: 0; overflow: auto; display: flex; flex-direction: column; gap: 10px; padding: 20px 22px; }
  .results + .foot { justify-content: flex-end; }
  .slack { display: flex; flex-direction: column; gap: 8px; margin-top: 6px; }
  .slack pre { margin: 0; padding: 12px 14px; background: var(--nav); border: 1px solid var(--line); border-radius: 10px; white-space: pre-wrap; word-break: break-all; line-height: 1.6; }
  .result { display: flex; gap: 12px; align-items: center; padding: 12px 14px; border: 1px solid var(--line); border-radius: 10px; }
  .name { width: 280px; flex-shrink: 0; }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .slack pre { border: 2px solid var(--line); }
  /* Flat, small and shadowless, so a status label never reads as a button. */
  :global(html[data-theme='brutal']) .pill {
    padding: 1px 6px;
    border-radius: 4px;
    font: 700 11px/1.5 var(--mono);
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text);
  }
  :global(html[data-theme='brutal']) .pill.open {
    background: var(--accent);
    color: var(--on-accent);
  }
  :global(html[data-theme='brutal']) .pill.blocked {
    background: var(--warn-bg);
  }
</style>
