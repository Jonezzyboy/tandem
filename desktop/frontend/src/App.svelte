<script lang="ts">
  import { onMount } from 'svelte'
  import { fly } from 'svelte/transition'
  import { leave } from './lib/motion'
  import { top } from './lib/stacks'
  import { activeEntries, app, currentId, init, loadInbox, navigate, runWhenFree, takeLink } from './lib/state.svelte'
  import { initSettings, modeActions, prefs, saveSettings, secretKey, shortcutFor } from './lib/settings.svelte'
  import { shortcutFromEvent } from './lib/keys'
  import { api } from './lib/api'
  import Sidebar from './components/Sidebar.svelte'
  import ChangeView from './components/ChangeView.svelte'
  import InboxView from './components/InboxView.svelte'
  import NewChange from './components/NewChange.svelte'
  import SettingsView from './components/SettingsView.svelte'
  import SetupView from './components/SetupView.svelte'
  import CommandPalette from './components/CommandPalette.svelte'
  import TesterSidebar from './components/TesterSidebar.svelte'
  import TesterHome from './components/TesterHome.svelte'
  import TesterChange from './components/TesterChange.svelte'
  import TesterRecent from './components/TesterRecent.svelte'
  import { initTester, loadQueue } from './lib/tester.svelte'
  import Icon from './components/Icon.svelte'

  const testerMode = $derived(prefs.settings.mode === 'tester')
  // Inbox and tester pages scroll a list of their own under a fixed header.
  const pageScrolls = $derived(app.route.name === 'settings' || app.route.name === 'setup' ||
    !(testerMode || ['inbox', 'ready', 'test', 'recent'].includes(app.route.name)))

  onMount(async () => {
    await initSettings()
    init()
    initTester()
    navigate(await firstRoute())
    takeLink()
  })

  // The checklist opens once: on a fresh install, or for an existing user
  // whose machine is missing something Tandem needs. It opens again when macOS
  // blocks a code folder, which would otherwise look like having no changes.
  async function firstRoute() {
    if (prefs.settings.setupSeen) {
      const blocked = prefs.sandboxed && (await api.codeRoots().catch(() => [])).some((r) => r.blocked)
      return blocked ? { name: 'setup' as const } : home()
    }
    const [items, changes] = await Promise.all([api.setup(), api.changes()]).catch(() => [[], []])
    if (!changes.length || items.some((i) => i.required && !i.ok)) return { name: 'setup' as const }
    saveSettings({ setupSeen: true })
    return home()
  }

  function home() {
    return prefs.settings.mode === 'tester' ? { name: 'ready' as const } : { name: 'inbox' as const }
  }

  function run(id: string) {
    switch (id) {
      case 'palette':
        app.palette = !app.palette
        return
      case 'newChange':
        return navigate({ name: 'new' })
      case 'inbox':
        return navigate(home())
      case 'settings':
        return navigate({ name: 'settings' })
      case 'refresh':
        // The open ChangeView refreshes itself, to show it's working.
        if (testerMode) loadQueue(true)
        else if (currentId()) window.dispatchEvent(new CustomEvent('tandem:command', { detail: id }))
        else loadInbox(true)
        return
      default:
        // Change-scoped actions are handled by the open ChangeView.
        if (currentId()) window.dispatchEvent(new CustomEvent('tandem:command', { detail: id }))
    }
  }

  // ⌘R is always taken over so the webview never reloads and drops state.
  function onKey(e: KeyboardEvent) {
    if (prefs.recording) return
    secretKey(e)
    const pressed = shortcutFromEvent(e)
    if (!pressed) return
    const action = modeActions().find((a) => shortcutFor(a.id) === pressed)
    if (action && (action.scope === 'app' || currentId())) {
      e.preventDefault()
      run(action.id)
      return
    }
    if (pressed === 'meta+r') {
      e.preventDefault()
      return
    }
    const jump = /^meta\+([1-9])$/.exec(pressed)
    if (jump && !testerMode) {
      const entry = activeEntries()[Number(jump[1]) - 1]
      if (entry) {
        e.preventDefault()
        navigate({ name: 'change', id: top(entry).id })
      }
    }
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="shell">
  {#if testerMode}<TesterSidebar />{:else}<Sidebar />{/if}
  <main class:scrolls={pageScrolls}>
    {#if app.route.name === 'settings'}
      <SettingsView />
    {:else if app.route.name === 'setup'}
      <SetupView />
    {:else if testerMode}
      {#if app.route.name === 'test'}
        {#key app.route.id}<TesterChange id={app.route.id} />{/key}
      {:else if app.route.name === 'recent'}
        <TesterRecent />
      {:else}
        <TesterHome />
      {/if}
    {:else if app.route.name === 'inbox' || app.route.name === 'ready' || app.route.name === 'test' || app.route.name === 'recent'}
      <InboxView />
    {:else if app.route.name === 'new'}
      <NewChange />
    {:else}
      {#key app.route.id}
        <ChangeView id={app.route.id} />
      {/key}
    {/if}
  </main>
  {#if app.palette}<CommandPalette {run} onclose={() => (app.palette = false)} />{/if}
  {#if app.error}
    <div class="toast" role="alert" out:fly={leave(8)}>
      <span class="toast-icon"><Icon name="alert" color="var(--warn)" /></span>
      <span class="selectable toast-text">{app.error}</span>
      {#if app.retry}
        <button class="btn small" onclick={runWhenFree} title="Wait for it to finish, then run this again">Run when free</button>
      {/if}
      <button class="icon-btn toast-close" aria-label="Dismiss" title="Dismiss" onclick={() => { app.error = ''; app.retry = null }}><Icon name="close" size={14} /></button>
    </div>
  {:else if app.notice}
    <div class="toast" class:ok={app.notice.ok} role="status" out:fly={leave(8)}>
      <span class="toast-icon"><Icon name={app.notice.ok ? 'check' : 'alert'} color={app.notice.ok ? 'var(--ok)' : 'var(--warn)'} /></span>
      <span class="selectable toast-text">{app.notice.text}</span>
      <button class="icon-btn toast-close" aria-label="Dismiss" title="Dismiss" onclick={() => (app.notice = null)}><Icon name="close" size={14} /></button>
    </div>
  {/if}
</div>

<style>
  .shell { display: flex; height: 100%; }
  main { flex: 1; min-width: 0; height: 100%; overflow: auto; }
  /* Always reserved, so content keeps its width when a page grows long enough to
     scroll. These pages take the scrollbar out of their right padding. */
  main.scrolls { overflow-y: scroll; }
  .toast {
    position: fixed;
    right: 20px;
    bottom: 20px;
    max-width: 520px;
    z-index: 50;
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 10px 10px 14px;
    background: var(--warn-bg);
    border: 1px solid var(--warn-border);
    border-radius: 10px;
    color: var(--warn-text);
    font-size: 13px;
    line-height: 1.45;
    box-shadow: 0 8px 24px var(--shadow);
    transition: opacity 200ms var(--ease-out), transform 200ms var(--ease-out);
    @starting-style { opacity: 0; transform: translateY(8px); }
  }
  /* Icon and close button sit on the first line of text, however many lines it wraps to. */
  .toast.ok { background: var(--ok-bg); border-color: var(--ok-border); color: var(--ok-text); }
  .toast.ok .toast-close { color: var(--ok-text); }
  .toast-icon { display: flex; flex-shrink: 0; margin-top: 1px; }
  .toast-text { flex: 1; min-width: 0; padding-top: 1px; overflow-wrap: anywhere; }
  .toast .btn { flex-shrink: 0; margin: -3px 0; }
  .toast-close { flex-shrink: 0; width: 24px; height: 24px; margin: -2px 0 -2px 4px; color: var(--warn-text); }
  .toast-close:hover:not(:disabled) { background: color-mix(in srgb, var(--warn-text) 12%, transparent); color: var(--warn-text); }
  @media (prefers-reduced-motion: reduce) {
    .toast { transition: opacity 200ms var(--ease-out); }
  }
  :global(html[data-theme='brutal']) .toast {
    border: 2px solid var(--line);
    border-radius: 8px;
    color: var(--line);
    box-shadow: 4px 4px 0 var(--line);
  }
  :global(html[data-theme='brutal']) .toast .toast-close:hover:not(:disabled) {
    background: #fff;
  }
</style>
