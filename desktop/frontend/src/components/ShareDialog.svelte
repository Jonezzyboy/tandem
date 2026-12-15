<script lang="ts">
  import { untrack } from 'svelte'
  import { ClipboardSetText } from '@wailsjs/runtime/runtime'
  import { api } from '@lib/api'
  import { fail } from '@lib/state.svelte'
  import { bareTitle } from '@lib/format'
  import type { ChangeView, ShareLinks, Unpushed } from '@lib/types'
  import Icon from './Icon.svelte'

  let { view, onclose }: { view: ChangeView; onclose: () => void } = $props()

  let note = $state('')
  let links = $state<ShareLinks | null>(null)
  // The note links was made with; copying waits while it lags the textarea.
  let linksNote = $state('')
  let copied = $state('')

  let linkSeq = 0
  $effect(() => {
    const n = note
    const t = setTimeout(() => {
      const seq = ++linkSeq
      api.shareLink(view.id, n).then((l) => {
        if (seq !== linkSeq) return
        links = l
        linksNote = n
      }).catch(fail)
    }, untrack(() => links) ? 300 : 0)
    return () => clearTimeout(t)
  })
  const stale = $derived(!links || linksNote !== note)

  // The tester checks out what's on origin, so local-only work never reaches them.
  let unpushed = $state<Unpushed[]>([])
  let pushing = $state<Record<string, boolean>>({})
  const recheck = () => api.shareCheck(view.id).then((u) => (unpushed = u ?? [])).catch(fail)
  recheck()

  async function push(leg: string) {
    pushing[leg] = true
    try {
      await api.pushLeg(view.id, leg)
    } catch (e) {
      fail(e)
    } finally {
      pushing[leg] = false
      recheck()
    }
  }

  function what(u: Unpushed) {
    const parts = [u.noBranch ? 'Branch not on GitHub' : u.commits ? `${u.commits} commit${u.commits === 1 ? '' : 's'} not pushed` : '']
    if (u.dirty) parts.push(`${u.dirty} file${u.dirty === 1 ? '' : 's'} uncommitted`)
    return parts.filter(Boolean).join(' · ')
  }
  const bare = $derived(bareTitle(view.title, view.titlePrefix))
  const slack = $derived(links ? `Ready to test: ${view.titlePrefix}${bare ? ` · ${bare}` : ''}\n${links.web}` : '')

  async function copy(what: 'link' | 'slack') {
    if (!links || stale) return
    await ClipboardSetText(what === 'link' ? links.web : slack)
    copied = what
    setTimeout(() => (copied = ''), 1600)
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') onclose()
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet" role="dialog" aria-modal="true" aria-labelledby="share-title">
  <header class="top">
    <h2 id="share-title">Share with a tester</h2>
    <button class="icon-btn close" aria-label="Close" onclick={onclose}><Icon name="close" /></button>
  </header>
  <div class="body">
    <div class="group">
      <span class="eyebrow">The link sets up</span>
      <div class="tags">
        {#each view.legs as l (l.repo)}
          <span class="tag mono" title={l.repo}>{l.name} · {l.branch}{l.pr ? ` · #${l.pr.number}` : ''}</span>
        {/each}
      </div>
    </div>
    {#if unpushed.length}
      <div class="group">
        <span class="small warn">The tester gets what's on GitHub, and these repos have work that isn't there yet:</span>
        {#each unpushed as u (u.leg)}
          <div class="unpushed">
            <span class="mono">{u.leg}</span>
            <span class="small warn grow">{what(u)}</span>
            {#if u.noBranch || u.commits}
              <button class="btn small" disabled={pushing[u.leg]} onclick={() => push(u.leg)}>{pushing[u.leg] ? 'Pushing…' : u.noBranch ? 'Push branch' : 'Push'}</button>
            {:else}
              <span class="small muted">commit to include</span>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
    <div class="field">
      <label for="share-note">Note for the tester <span class="muted">· optional</span></label>
      <textarea id="share-note" class="input" rows="4" bind:value={note} placeholder="Setup, test data, feature flags…"></textarea>
    </div>
    <div class="link mono small selectable">{links?.web ?? 'Making the link…'}</div>
  </div>
  <footer class="foot">
    <span class="small muted">Opens in the tester's Tandem with every branch, PR and the Jira ticket filled in</span>
    <button class="btn" disabled={stale} onclick={() => copy('slack')}>{copied === 'slack' ? 'Copied' : 'Copy for Slack'}</button>
    <button class="btn primary" disabled={stale} onclick={() => copy('link')}><Icon name="link" />{copied === 'link' ? 'Copied' : 'Copy link'}</button>
  </footer>
</div>

<style>
  .scrim { position: fixed; inset: 0; background: var(--scrim); z-index: 30; }
  .sheet {
    position: fixed; top: 12vh; left: 50%; transform: translateX(-50%); z-index: 31; width: min(640px, calc(100vw - 48px));
    max-height: 80vh; display: flex; flex-direction: column;
    background: var(--panel); border: 1px solid var(--line-2); border-radius: 14px; box-shadow: 0 24px 60px var(--shadow);
  }
  .top { display: flex; align-items: center; gap: 12px; padding: 16px 22px; border-bottom: 1px solid var(--line); }
  h2 { margin: 0; font-family: var(--display); font-weight: 700; font-size: 22px; }
  .close { margin-left: auto; }
  .small { font-size: 12px; }
  .body { flex: 1; min-height: 0; overflow: auto; display: flex; flex-direction: column; gap: 18px; padding: 20px 22px; }
  .group { display: flex; flex-direction: column; gap: 8px; }
  .tags { display: flex; flex-wrap: wrap; gap: 6px; }
  .unpushed { display: flex; align-items: center; gap: 12px; padding: 8px 12px; border-radius: 8px; background: var(--warn-row); border: 1px solid var(--warn-border); }
  .grow { flex: 1; min-width: 0; }
  .tag { padding: 5px 10px; border-radius: 8px; background: var(--raised); font-size: 12px; }
  .link { padding: 8px 12px; border-radius: 8px; background: var(--nav); border: 1px solid var(--line); color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .foot { display: flex; align-items: center; gap: 12px; padding: 14px 22px; border-top: 1px solid var(--line); }
  .foot span { flex: 1; min-width: 0; }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .unpushed { border: 2px solid var(--line); }
</style>
