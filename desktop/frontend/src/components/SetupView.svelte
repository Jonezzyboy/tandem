<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { api } from '@lib/api'
  import { copier } from '@lib/copy.svelte'
  import { fail, loadInbox, navigate } from '@lib/state.svelte'
  import { addRoot, prefs, saveSettings, type Account } from '@lib/settings.svelte'
  import * as App from '@wailsjs/go/main/App'
  import type { DeviceCode, SetupItem } from '@lib/types'
  import Icon from './Icon.svelte'

  let items = $state<SetupItem[] | null>(null)
  let checking = $state(false)
  // Notifications asked for and refused, so only System Settings can turn them on.
  let refused = $state(false)
  // The code the user is entering on github.com while sign-in waits.
  let signin = $state<DeviceCode | null>(null)
  const clip = copier()
  onDestroy(clip.stop)

  const firstRun = !prefs.settings.setupSeen
  const missing = $derived((items ?? []).filter((i) => i.required && !i.ok).length)

  async function recheck() {
    checking = true
    try {
      items = await api.setup()
      App.Account().then((a) => { prefs.account = a as unknown as Account })
    } catch (e) {
      fail(e)
    } finally {
      checking = false
    }
  }

  onMount(() => {
    recheck()
    // Fixes happen in Terminal or System Settings; coming back rechecks.
    window.addEventListener('focus', recheck)
    return () => window.removeEventListener('focus', recheck)
  })

  async function fix(it: SetupItem) {
    try {
      switch (it.fix) {
        case 'terminal':
          return await api.runSetupFix(it.id)
        case 'folder':
          if (await addRoot(true)) await recheck()
          return
        case 'notifications':
          if (refused) return await api.openNotificationSettings()
          refused = !(await api.allowNotifications()).allowed
          return await recheck()
        case 'github':
          signin = await api.githubSignIn()
          try {
            await api.githubSignInWait(signin)
          } finally {
            signin = null
          }
          return await recheck()
        case 'settings':
          navigate({ name: 'settings' })
          requestAnimationFrame(() => document.getElementById(`s-${it.id}`)?.scrollIntoView())
      }
    } catch (e) {
      fail(e)
    }
  }

  function fixLabel(it: SetupItem): string {
    switch (it.fix) {
      case 'terminal':
        return it.id === 'gh' && it.detail.startsWith('Not signed in') ? 'Sign in in Terminal' : 'Install in Terminal'
      case 'folder':
        return 'Choose folder'
      case 'github':
        return 'Sign in with GitHub'
      case 'notifications':
        return refused ? 'Open System Settings' : 'Allow notifications'
      default:
        return 'Set up'
    }
  }

  async function setMode(mode: 'developer' | 'tester') {
    await saveSettings({ mode })
    recheck()
  }

  let demoing = $state(false)

  async function tryDemo() {
    demoing = true
    try {
      await api.startDemo()
      prefs.demo = true
      prefs.account = (await App.Account()) as unknown as Account
      await saveSettings({ setupSeen: true })
      loadInbox(true)
      navigate({ name: 'change', id: 'DEMO-12' })
    } catch (e) {
      fail(e)
    } finally {
      demoing = false
    }
  }

  async function finish() {
    await saveSettings({ setupSeen: true })
    navigate(prefs.settings.mode === 'tester' ? { name: 'ready' } : { name: 'inbox' })
  }
</script>

<div class="page">
  <header style="--wails-draggable: drag">
    <div class="muted mono small">{firstRun ? 'Welcome' : 'Setup'}</div>
    <h1>{firstRun ? 'Set up Tandem' : 'Setup checklist'}</h1>
    <p class="muted lead">Tandem drives git and GitHub across every clone of a change. Check that this Mac has what it needs.</p>
  </header>

  <fieldset class="modes">
    <legend>How will you use Tandem?</legend>
    <label class="mode" class:on={prefs.settings.mode === 'developer'}>
      <input type="radio" name="setup-mode" checked={prefs.settings.mode === 'developer'} onchange={() => setMode('developer')} />
      <span class="text">
        <span class="title">Developer</span>
        <span class="small muted">Start changes across repos, open their PRs together and merge them in order.</span>
      </span>
    </label>
    <label class="mode" class:on={prefs.settings.mode === 'tester'}>
      <input type="radio" name="setup-mode" checked={prefs.settings.mode === 'tester'} onchange={() => setMode('tester')} />
      <span class="text">
        <span class="title">Tester</span>
        <span class="small muted">See tickets ready to test and put every repo on one with a click. Needs Jira.</span>
      </span>
    </label>
  </fieldset>

  <ol class="items" aria-busy={checking}>
    {#if !items}
      <li class="item muted">Checking this Mac…</li>
    {:else}
      {#each items as it (it.id)}
        <li class="item" class:done={it.ok}>
          {#if it.ok}
            <Icon name="check" size={20} color="var(--ok)" />
          {:else if it.required}
            <Icon name="alert" size={20} color="var(--warn)" />
          {:else}
            <Icon name="clock" size={20} color="var(--muted)" />
          {/if}
          <div class="text">
            <div class="title">{it.title}{#if !it.required}<span class="tag">Optional</span>{/if}</div>
            {#if it.fix === 'github' && signin}
              <div class="device">
                <button class="code-chip" class:copied={clip.copied} onclick={() => clip.copy(signin!.userCode)} title="Click to copy" aria-label="Copy code {signin.userCode}">
                  <span class="code mono">{signin.userCode}</span>
                  {#if clip.copied}<Icon name="tick" size={16} color="var(--ok)" />{:else}<Icon name="copy" size={16} color="var(--muted)" />{/if}
                </button>
                <span class="small" class:muted={!clip.copied} class:ok={clip.copied} aria-live="polite">
                  {#if clip.copied}Copied. Paste it on GitHub.{:else}<Icon name="running" size={13} spin />Waiting for you to approve on GitHub…{/if}
                </span>
              </div>
            {:else}
              <div class="small" class:muted={it.ok || !it.required} class:warn={!it.ok && it.required}>{it.detail}</div>
            {/if}
          </div>
          {#if !it.ok && it.fix}
            {#if it.fix === 'github' && signin}
              <button class="btn small primary" onclick={() => api.openURL(signin!.verificationUri)}>Open GitHub<Icon name="external" size={12} /></button>
            {:else}
              <button class="btn small" class:primary={it.required} onclick={() => fix(it)}>{fixLabel(it)}</button>
            {/if}
          {/if}
        </li>
      {/each}
    {/if}
  </ol>
  {#if !prefs.demo}
    <div class="item">
      <Icon name="play" size={20} color="var(--muted)" />
      <div class="text">
        <div class="title">Try it first</div>
        <div class="small muted">Explore Tandem with sample repos and pull requests, without signing in. Leave the demo from Settings.</div>
      </div>
      <button class="btn small" disabled={demoing} onclick={tryDemo}>{demoing ? 'Setting up…' : 'Try with sample data'}</button>
    </div>
  {/if}

  <div class="foot">
    <button class="btn" disabled={checking} onclick={recheck}><Icon name="refresh" spin={checking} />Check again</button>
    <span class="muted small grow">
      {#if missing}{missing} required {missing === 1 ? 'item needs' : 'items need'} attention. You can still look around.{:else if items}Everything Tandem needs is here.{/if}
    </span>
    <button class="btn" class:primary={!missing} onclick={finish}>{firstRun ? (missing ? 'Skip for now' : 'Start using Tandem') : 'Done'}</button>
  </div>
</div>

<style>
  .page { padding: 0 calc(32px - var(--scrollbar)) 40px 32px; display: flex; flex-direction: column; gap: 24px; max-width: 760px; }
  header { padding-top: 28px; }
  h1 { margin: 4px 0 0; font-family: var(--display); font-weight: 700; font-size: 30px; }
  .lead { margin: 10px 0 0; line-height: 1.55; font-size: 14px; }
  .small { font-size: 12.5px; }
  .modes { border: 0; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
  .modes legend { font-size: 14px; font-weight: 500; margin-bottom: 10px; }
  .mode { display: flex; gap: 12px; align-items: flex-start; padding: 14px 16px; border-radius: 12px; background: var(--panel); border: 1px solid var(--line); cursor: pointer; }
  .mode.on { background: var(--accent-bg); border-color: var(--accent); }
  .mode input { width: 16px; height: 16px; margin: 3px 0 0; accent-color: var(--accent); }
  .items { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 10px; }
  .item {
    display: flex; align-items: center; gap: 14px; padding: 14px 16px;
    background: var(--panel); border: 1px solid var(--line); border-radius: 12px;
  }
  .item.done { background: transparent; }
  .text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; line-height: 1.45; }
  .title { font-weight: 500; font-size: 14px; display: flex; align-items: center; gap: 8px; }
  .tag { font-size: 11px; font-weight: 400; color: var(--muted); border: 1px solid var(--line-2); border-radius: 999px; padding: 0 7px; }
  .foot { display: flex; align-items: center; gap: 14px; }
  .grow { flex: 1; }
  .device { display: flex; align-items: center; gap: 12px; margin-top: 5px; }
  .device .small { display: inline-flex; align-items: center; gap: 6px; }
  .code-chip {
    display: inline-flex; align-items: center; gap: 10px; height: 40px; padding: 0 12px 0 14px;
    background: var(--nav); border: 1px solid var(--line-2); border-radius: 8px; color: var(--text); cursor: pointer; font: inherit;
  }
  .code-chip:hover { background: var(--hover); }
  .code-chip.copied { border-color: var(--ok-border); }
  .code { font-weight: 700; font-size: 17px; letter-spacing: 0.14em; }
  .ok { color: var(--ok-text); }
</style>
