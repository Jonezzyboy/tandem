<script lang="ts">
  import { onDestroy, untrack } from 'svelte'
  import { armer } from '@lib/copy.svelte'
  import { fade } from 'svelte/transition'
  import { quintOut } from 'svelte/easing'
  import {
    addRoot, modeActions, checkUpdate, installUpdate, restartToUpdate, languages, notifyKinds, prefs, problem, saveSettings, shortcutFor, themes,
    upgradeCommand, type NotifyKind, type ThemeId, type TriageSettings,
  } from '@lib/settings.svelte'
  import { keycaps, shortcutFromEvent } from '@lib/keys'
  import * as App from '@wailsjs/go/main/App'
  import { api, errorText } from '@lib/api'
  import type { JiraAccount, NotifyStatus, RootInfo } from '@lib/types'
  import { fail, loadInbox, navigate } from '@lib/state.svelte'
  import { ClipboardSetText } from '@wailsjs/runtime/runtime'
  import Avatar from './Avatar.svelte'
  import Kbd from './Kbd.svelte'
  import StatusPicker from './StatusPicker.svelte'
  import Icon from './Icon.svelte'
  import Picker from './Picker.svelte'

  let recording = $state<string | null>(null)
  let appIcons = $state<{ id: string; name: string; svg: string }[]>([])
  App.AppIcons().then((list) => { appIcons = list })
  let pending = $state('')
  let recordError = $state('')
  // Custom commands being typed, per language, seeded from saved "cmd:" choices.
  let commands = $state<Record<string, string>>(untrack(() =>
    Object.fromEntries(Object.entries(prefs.settings.editors).filter(([, v]) => v.startsWith('cmd:')).map(([k, v]) => [k, v.slice(4)])),
  ))
  // The field that just saved, ticked briefly: the page saves as you go, so each save confirms itself.
  let saved = $state('')
  let savedTimer: ReturnType<typeof setTimeout> | undefined
  onDestroy(() => clearTimeout(savedTimer))
  function flash(key: string) {
    saved = key
    clearTimeout(savedTimer)
    savedTimer = setTimeout(() => (saved = ''), 1500)
  }
  async function saveField(key: string, next: Parameters<typeof saveSettings>[0]) {
    if (await saveSettings(next)) flash(key)
  }
  const dev = $derived(prefs.settings.mode === 'developer')

  function choiceKind(lang: string): string {
    const c = prefs.settings.editors[lang] ?? ''
    return c.startsWith('cmd:') ? 'cmd' : c
  }

  function setEditor(lang: string, choice: string) {
    saveField(`editor-${lang}`, { editors: { ...prefs.settings.editors, [lang]: choice } })
  }

  let triageTest = $state<{ running: boolean, ok: boolean, text: string }>({ running: false, ok: false, text: '' })

  function saveTriage(next: Partial<TriageSettings>, key = '') {
    triageTest = { running: false, ok: false, text: '' }
    const patch = { triage: { ...prefs.settings.triage, ...next } }
    if (key) saveField(key, patch)
    else saveSettings(patch)
  }

  async function testTriage() {
    // A cold model loads into memory first, which can take several seconds.
    triageTest = { running: true, ok: false, text: 'Testing…' }
    try {
      triageTest = { running: false, ok: true, text: await App.TestTriage(prefs.settings.triage as never) }
    } catch (e) {
      triageTest = { running: false, ok: false, text: errorText(e) }
    }
  }

  function onPick(lang: string, value: string) {
    setEditor(lang, value === 'cmd' ? `cmd:${commands[lang] ?? ''}` : value)
  }

  const MERGE_METHODS = [
    { id: 'squash', label: 'Squash', note: 'One commit per PR on main' },
    { id: 'merge', label: 'Merge commit', note: 'Keeps every commit, plus a merge commit' },
    { id: 'rebase', label: 'Rebase', note: 'Every commit lands on main, no merge commit' },
  ] as const

  const scopes = [
    { id: 'app', label: 'Anywhere' },
    { id: 'change', label: 'On a change' },
  ] as const

  function startRecording(id: string) {
    recording = id
    pending = ''
    recordError = ''
    prefs.recording = true
  }

  function stopRecording() {
    recording = null
    pending = ''
    prefs.recording = false
  }

  function onKey(e: KeyboardEvent) {
    if (!recording) return
    e.preventDefault()
    e.stopPropagation()
    if (e.key === 'Escape') {
      stopRecording()
      return
    }
    const s = shortcutFromEvent(e)
    if (!s) return
    pending = s
    recordError = problem(recording, s)
    if (!recordError) {
      saveSettings({ keys: { ...prefs.settings.keys, [recording]: s } })
      stopRecording()
    }
  }

  function reset(id: string) {
    const keys = { ...prefs.settings.keys }
    delete keys[id]
    saveSettings({ keys })
  }

  function resetAll() {
    saveSettings({ keys: {} })
  }

  onDestroy(() => {
    prefs.recording = false
  })

  async function leaveDemo() {
    try {
      await api.stopDemo()
      prefs.demo = false
      prefs.account = (await App.Account()) as unknown as typeof prefs.account
      loadInbox(true)
      navigate({ name: 'setup' })
    } catch (e) {
      fail(e)
    }
  }

  async function signOut() {
    try {
      await api.githubSignOut()
    } catch (e) {
      fail(e)
    }
    prefs.account = (await App.Account()) as unknown as typeof prefs.account
  }

  let jiraAccount = $state<JiraAccount | null>(null)
  let jiraEmail = $state(untrack(() => prefs.settings.jira?.email ?? ''))
  let jiraToken = $state('')
  let jiraError = $state('')
  api.jiraAccount().then((a) => (jiraAccount = a))
  // Email and token save together on Save, unlike the rest of the page.
  const jiraDirty = $derived(jiraEmail.trim() !== (prefs.settings.jira.email ?? '') || jiraToken !== '')

  async function saveJira() {
    try {
      jiraAccount = await api.saveJira(jiraEmail, jiraToken)
      // SaveJira writes settings itself; keep the copy here in step so later saves don't revert it.
      prefs.settings = { ...prefs.settings, jira: { ...prefs.settings.jira, email: jiraAccount.email } }
      jiraToken = ''
      jiraError = ''
      flash('jira')
    } catch (e) {
      jiraError = errorText(e)
    }
  }

  function saveTester(next: Partial<typeof prefs.settings.tester>, key = '') {
    const patch = { tester: { ...prefs.settings.tester, ...next } }
    if (key) saveField(key, patch)
    else saveSettings(patch)
  }

  const parseAlsoBuild = (text: string) => text.split('\n').map((l) => l.trim().split(/\s+/))
    .filter((w) => w.length === 2).map(([when, build]) => ({ when, build }))

  let jiraStatuses = $state<string[] | null>(null)
  let jiraStatusesError = $state('')
  const jiraSite = $derived(prefs.settings.jira.site)
  $effect(() => {
    if (!jiraSite) return
    jiraStatusesError = ''
    api.jiraStatuses().then((s) => (jiraStatuses = s)).catch((e) => { jiraStatuses = []; jiraStatusesError = errorText(e) })
  })

  const customised = $derived(Object.keys(prefs.settings.keys).length)

  let roots = $state<RootInfo[] | null>(null)
  const loadRoots = () => api.codeRoots().then((r) => (roots = r))
  loadRoots()

  async function pickRoot() {
    if (await addRoot()) loadRoots()
  }

  async function setRoots(next: string[]) {
    await saveSettings({ roots: next })
    loadRoots()
  }
  // Dropping every custom folder asks by a second click.
  const defaultArm = armer()
  onDestroy(defaultArm.stop)
  function useDefault() {
    if (defaultArm.confirm()) setRoots([])
  }

  const sections = $derived([
    ['s-mode', 'Mode'], ['s-account', 'Account'], ['s-roots', 'Repositories'], ...(dev ? [['s-general', 'General']] : []),
    ['s-jira', 'Jira'], ['s-theme', 'Appearance'], ['s-keys', 'Shortcuts'], ...(dev ? [['s-editors', 'Editors']] : []),
    ['s-notifications', 'Notifications'], ...(dev ? [['s-triage', 'Triage']] : []), ...(prefs.sandboxed ? [] : [['s-updates', 'Updates']]), ['s-about', 'About'],
  ])

  // The section under the pinned links, marked as the current one.
  let current = $state('s-mode')
  let pinnedEl = $state<HTMLElement>()
  let jumpEl = $state<HTMLElement>()
  // The links scroll sideways on a narrow window; keep the current one in view.
  $effect(() => {
    if (!current || !jumpEl) return
    const b = jumpEl.querySelector<HTMLElement>('[aria-current]')
    if (b) jumpEl.scrollLeft = b.offsetLeft - (jumpEl.clientWidth - b.offsetWidth) / 2
  })
  $effect(() => {
    const scroller = pinnedEl?.closest('main')
    if (!scroller) return
    const ids = sections.map(([id]) => id)
    const onScroll = () => {
      const line = (pinnedEl?.getBoundingClientRect().bottom ?? 0) + 24
      current = [...ids].reverse().find((id) => (document.getElementById(id)?.closest('section')?.getBoundingClientRect().top ?? Infinity) <= line) ?? ids[0]
    }
    onScroll()
    scroller.addEventListener('scroll', onScroll, { passive: true })
    return () => scroller.removeEventListener('scroll', onScroll)
  })

  // Arrow keys move the choice within a radio group, as native radios do.
  function arrows(e: KeyboardEvent) {
    const step = ({ ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 } as Record<string, number>)[e.key]
    if (!step) return
    const items = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[role="radio"]')]
    const i = items.indexOf(document.activeElement as HTMLElement)
    if (i < 0) return
    e.preventDefault()
    const next = items[(i + step + items.length) % items.length]
    next.focus()
    next.click()
  }

  let notifyStatus = $state<NotifyStatus | null>(null)
  let notifyRefused = $state(false)
  let notifyTest = $state<{ running: boolean; ok: boolean; text: string }>({ running: false, ok: false, text: '' })

  async function testNotification() {
    notifyTest = { running: true, ok: false, text: 'Sending…' }
    try {
      notifyTest = { running: false, ok: true, text: await api.testNotification() }
    } catch (e) {
      notifyTest = { running: false, ok: false, text: errorText(e) }
    }
  }
  api.notificationStatus().then((s) => (notifyStatus = s))

  async function allowNotifications() {
    try {
      if (notifyRefused) return await api.openNotificationSettings()
      notifyStatus = await api.allowNotifications()
      notifyRefused = !notifyStatus.allowed
    } catch (e) {
      prefs.error = errorText(e)
    }
  }

  let copiedUpgrade = $state(false)
  async function copyUpgrade() {
    await ClipboardSetText(upgradeCommand)
    copiedUpgrade = true
    setTimeout(() => (copiedUpgrade = false), 1600)
  }

  function setNotify(kind: NotifyKind, on: boolean) {
    saveSettings({ notify: { ...prefs.settings.notify, [kind]: on } })
  }
</script>

<svelte:window onkeydowncapture={onKey} onfocus={() => api.notificationStatus().then((s) => (notifyStatus = s))} />

<div class="page">
  <header style="--wails-draggable: drag">
    <div class="muted mono small">Saved as you change them</div>
    <h1>Settings</h1>
  </header>

  <div class="pinned" bind:this={pinnedEl}>
    <nav class="jump" aria-label="Sections" bind:this={jumpEl}>
      {#each sections as [id, label] (id)}
        <button aria-current={current === id ? 'location' : undefined} onclick={() => document.getElementById(id)?.closest('section')?.scrollIntoView({ block: 'start' })}>{label}</button>
      {/each}
    </nav>
    {#if prefs.error}<div class="banner" role="alert">{prefs.error}</div>{/if}
  </div>

  <section aria-labelledby="s-mode">
    <h2 id="s-mode">How you use Tandem</h2>
    <fieldset class="modes">
      <legend class="sr-only">Mode</legend>
      <label class="mode" class:on={prefs.settings.mode === 'developer'}>
        <input type="radio" name="mode" checked={prefs.settings.mode === 'developer'} onchange={() => saveSettings({ mode: 'developer' })} />
        <span class="stack">
          <span class="mode-name">Developer</span>
          <span class="small muted">Start changes across repos, open PRs and run the merge train.</span>
        </span>
      </label>
      <label class="mode" class:on={prefs.settings.mode === 'tester'}>
        <input type="radio" name="mode" checked={prefs.settings.mode === 'tester'} onchange={() => saveSettings({ mode: 'tester' })} />
        <span class="stack">
          <span class="mode-name">Tester</span>
          <span class="small muted">See the changes waiting to be tested, put every repo on one with a click, and back on main when you're done.</span>
        </span>
      </label>
    </fieldset>
    {#if prefs.settings.mode === 'tester'}
      <div class="card general tester">
        <div class="statuses">
          <div class="stack">
            <span>Statuses that mean a ticket is ready to test</span>
            <span class="small muted">Tickets in any of these show under Ready to test. The verdicts offered are each ticket's own moves out of its status.</span>
          </div>
          <StatusPicker selected={prefs.settings.tester.statuses} options={jiraStatuses}
            onchange={(next) => saveTester({ statuses: next })} />
          {#if !prefs.settings.jira.site}
            <span class="small muted">Add your Jira site below to choose from its statuses.</span>
          {:else if jiraStatusesError}
            <span class="small warn">Couldn't read Jira's statuses: {jiraStatusesError}</span>
          {:else if !prefs.settings.tester.statuses.length}
            <span class="small warn">None chosen yet, so nothing shows under Ready to test.</span>
          {/if}
        </div>
        <label class="choice">
          <input type="checkbox" checked={prefs.settings.tester.cloneMissing} onchange={(e) => saveTester({ cloneMissing: e.currentTarget.checked })} />
          Clone a change's repos that aren't on this machine yet
        </label>
        <label class="stack">
          <span>Also build {@render tick('also-build')}</span>
          <span class="small muted">One rule per line: a repo, then a package to build whenever that repo is under test, e.g. <span class="mono">acme/ui acme/console/web</span>. Packages that depend on others build after them.</span>
          <textarea class="input mono" rows="3" placeholder="acme/ui acme/console/web"
                    value={prefs.settings.tester.alsoBuild.map((b) => `${b.when} ${b.build}`).join('\n')}
                    onchange={(e) => saveTester({ alsoBuild: parseAlsoBuild(e.currentTarget.value) }, 'also-build')}></textarea>
        </label>
        {#if !prefs.settings.jira.site}<span class="small warn">Add your Jira site below so Tandem can find tickets to test.</span>{/if}
      </div>
    {/if}
  </section>

  <section aria-labelledby="s-account">
    <h2 id="s-account">Account</h2>
    <div class="card account">
      <Avatar account={prefs.account} size={44} />
      {#if prefs.demo}
        <div class="stack">
          <span class="name">Sample data</span>
          <span class="muted small">You're trying Tandem with sample repos. Leaving deletes them.</span>
        </div>
        <button class="btn small" onclick={leaveDemo}>Leave demo</button>
      {:else if prefs.account && !prefs.account.error}
        <div class="stack">
          <span class="name">{prefs.account.name || prefs.account.login}</span>
          <span class="muted small mono">@{prefs.account.login} · github.com</span>
        </div>
        {#if prefs.sandboxed}
          <button class="btn small" onclick={signOut}>Sign out</button>
        {:else}
          <span class="muted small note">Tandem uses your <span class="mono">gh</span> login. Switch accounts with <span class="mono">gh auth switch</span>.</span>
        {/if}
      {:else}
        <div class="stack">
          <span class="name">Not signed in</span>
          <span class="warn small">{prefs.account?.error ?? 'Checking gh…'}</span>
        </div>
        {#if prefs.sandboxed}
          <button class="btn small primary" onclick={() => navigate({ name: 'setup' })}>Sign in</button>
        {/if}
      {/if}
    </div>
  </section>

  <section aria-labelledby="s-roots">
    <div class="section-head">
      <h2 id="s-roots">Repositories</h2>
      {#if prefs.settings.roots.length && !prefs.demo}<button class="btn small" class:warn={defaultArm.armed} onclick={useDefault}>{defaultArm.armed ? 'Drop these folders and use the default?' : 'Use the default'}</button>{/if}
    </div>
    <div class="card general">
      <p class="muted small intro">Folders holding your clones as <span class="mono">&lt;owner&gt;/&lt;repo&gt;</span>. New changes pick repos from here.{' '}{#if !prefs.settings.roots.length}This is the default; <span class="mono">td</span> uses it too.{:else}<span class="mono">td</span> reads <span class="mono">$TANDEM_ROOT</span> instead.{/if}</p>
      <ul class="roots">
        {#each roots ?? [] as r (r.path)}
          <li>
            <Icon name="folder" color="var(--muted)" />
            <span class="mono grow selectable">{r.path}</span>
            <span class="small" class:muted={r.repos > 0} class:warn={r.repos === 0}>{r.repos === 1 ? '1 repo' : `${r.repos} repos`}</span>
            <button class="icon-btn" aria-label="Show {r.path} in Finder" title="Show in Finder" onclick={() => api.openFolder(r.path)}><Icon name="external" /></button>
            {#if prefs.settings.roots.length && !prefs.demo}
              <button class="icon-btn" aria-label="Stop searching {r.path}" title="Remove" onclick={() => setRoots(prefs.settings.roots.filter((p) => p !== r.path))}><Icon name="trash" /></button>
            {/if}
          </li>
        {/each}
      </ul>
      {#if !prefs.demo}
        <div><button class="btn small" onclick={pickRoot}><Icon name="plus" />Add folder</button></div>
      {/if}
    </div>
  </section>

  {#if dev}
    <section aria-labelledby="s-general">
      <h2 id="s-general">General</h2>
      <div class="card general">
        <fieldset class="field">
          <legend>Merge train default</legend>
          <div class="choices">
            {#each MERGE_METHODS as m (m.id)}
              <label class="choice">
                <input type="radio" name="merge-method" value={m.id} checked={prefs.settings.mergeMethod === m.id}
                  onchange={() => saveSettings({ mergeMethod: m.id })} />
                <span class="stack"><span>{m.label}</span><span class="small muted">{m.note}</span></span>
              </label>
            {/each}
          </div>
        </fieldset>
        <label class="choice">
          <input type="checkbox" checked={prefs.settings.draftPRs} onchange={(e) => saveSettings({ draftPRs: e.currentTarget.checked })} />
          Open new PRs as drafts by default
        </label>
      </div>
    </section>
  {/if}

  <section aria-labelledby="s-jira">
    <h2 id="s-jira">Jira</h2>
    <div class="card general">
      <p class="muted small intro">Lets a pasted ticket link fill in the change’s title and show the ticket’s status. Without it, the link is still kept.</p>
      <label class="setting">
        <span>Jira site {@render tick('jira-site')}</span>
        <input class="input mono" placeholder="https://acme.atlassian.net" value={prefs.settings.jira.site}
          onchange={(e) => saveField('jira-site', { jira: { ...prefs.settings.jira, site: e.currentTarget.value } })} />
      </label>
      <label class="setting">
        <span>Atlassian account email</span>
        <input class="input" type="email" placeholder="you@company.com" bind:value={jiraEmail} autocomplete="off" />
      </label>
      <label class="setting">
        <span>API token <span class="muted small">· kept in the Keychain</span></span>
        <input class="input mono" type="password" bind:value={jiraToken} autocomplete="off"
          placeholder={jiraAccount?.hasToken ? 'Saved; paste a new one to replace it' : 'Paste a token'} />
      </label>
      <div class="triage-test">
        <button class="btn small" class:primary={jiraDirty} disabled={!jiraEmail.trim()} onclick={saveJira}>Save</button>
        <button class="link small" onclick={() => api.openURL('https://id.atlassian.com/manage-profile/security/api-tokens')}>Create a token</button>
        {#if jiraError}
          <span class="small warn" role="status">{jiraError}</span>
        {:else if jiraDirty}
          <span class="small muted">Press Save to keep your email and token</span>
        {:else if jiraAccount && !jiraAccount.hasToken}
          <span class="small muted">No token saved</span>
        {/if}
        {@render tick('jira')}
      </div>
      {#if dev}
        {#each [{ key: 'onPRs', label: 'When a change\'s PRs open, move its ticket to' }, { key: 'onMerged', label: 'When the merge train finishes, move it to' }] as f (f.key)}
          {@const current = prefs.settings.jira[f.key as 'onPRs' | 'onMerged']}
          <div class="setting">
            <span>{f.label}</span>
            <Picker value={current} label={f.label} placeholder="Leave it where it is" mono={false} disabled={!prefs.settings.jira.site}
                    options={[
                      { value: '', label: 'Leave it where it is' },
                      ...(current && !(jiraStatuses ?? []).includes(current) ? [{ value: current, label: current }] : []),
                      ...(jiraStatuses ?? []).map((st) => ({ value: st, label: st })),
                    ]}
                    onchange={(v) => saveSettings({ jira: { ...prefs.settings.jira, [f.key]: v } })} />
          </div>
        {/each}
      {/if}
    </div>
  </section>

  <section aria-labelledby="s-theme">
    <h2 id="s-theme">Appearance</h2>
    <div class="themes" role="radiogroup" tabindex="-1" aria-labelledby="s-theme" onkeydown={arrows}>
      {#each themes.filter((t) => !t.hidden || prefs.settings.theme === t.id) as t (t.id)}
        {@const preview = t.id === 'system' ? (prefs.systemDark ? 'graphite' : 'paper') : t.id}
        <button
          class="theme"
          class:on={prefs.settings.theme === t.id}
          role="radio"
          aria-checked={prefs.settings.theme === t.id}
          tabindex={prefs.settings.theme === t.id ? 0 : -1}
          onclick={() => saveSettings({ theme: t.id as ThemeId })}
        >
          <div class="preview" data-theme={preview}>
            <div class="p-nav">
              <span class="p-line"></span><span class="p-line short"></span><span class="p-line"></span>
            </div>
            <div class="p-main">
              <span class="p-title"></span>
              <div class="p-row"><span class="p-dot ok"></span><span class="p-line"></span></div>
              <div class="p-row warnrow"><span class="p-dot warn"></span><span class="p-line"></span></div>
              <span class="p-button"></span>
            </div>
          </div>
          <div class="theme-label">
            <span>{t.name}</span>
            <span class="muted small">{t.note}</span>
          </div>
        </button>
      {/each}
    </div>
    <h3 id="s-icon">App icon</h3>
    <div class="icons" role="radiogroup" tabindex="-1" aria-labelledby="s-icon" onkeydown={arrows}>
      {#each appIcons as icon (icon.id)}
        <button
          class="app-icon"
          class:on={prefs.settings.appIcon === icon.id}
          role="radio"
          aria-checked={prefs.settings.appIcon === icon.id}
          tabindex={prefs.settings.appIcon === icon.id || (!prefs.settings.appIcon && icon === appIcons[0]) ? 0 : -1}
          onclick={() => saveSettings({ appIcon: icon.id })}
        >
          <img src="data:image/svg+xml,{encodeURIComponent(icon.svg)}" alt="" />
          <span class="small">{icon.name}</span>
        </button>
      {/each}
    </div>
  </section>

  <section aria-labelledby="s-keys">
    <div class="section-head">
      <h2 id="s-keys">Keyboard shortcuts</h2>
      {#if customised}<button class="btn small" onclick={resetAll}>Reset all to defaults</button>{/if}
    </div>
    {#each scopes.filter((sc) => dev || sc.id === 'app') as scope (scope.id)}
      <div class="card keys">
        <div class="eyebrow">{scope.label}</div>
        {#each modeActions().filter((a) => a.scope === scope.id) as a (a.id)}
          {@const custom = prefs.settings.keys[a.id] !== undefined}
          <div class="key-row" class:recording={recording === a.id}>
            <span class="grow">{a.label}</span>
            {#if recording === a.id}
              <span class="small" class:warn={recordError} class:muted={!recordError}>{recordError || 'Press the new shortcut · Esc to cancel'}</span>
            {:else if custom}
              <button class="link small" onclick={() => reset(a.id)} aria-label="Reset {a.label} to its default">Reset</button>
            {/if}
            <button class="kbd-btn"
                    aria-label="{recording === a.id ? 'Cancel changing' : 'Change'} the shortcut for {a.label}"
                    title={recording === a.id ? 'Click or press Esc to cancel' : 'Click to change'}
                    onclick={() => (recording === a.id ? stopRecording() : startRecording(a.id))}>
              {#if recording !== a.id}<Kbd keys={keycaps(shortcutFor(a.id))} />{:else if pending}<Kbd keys={keycaps(pending)} />{:else}<span class="small muted">Recording…</span>{/if}
            </button>
          </div>
        {/each}
        {#if scope.id === 'app'}
          <div class="key-row fixed">
            <span class="grow">Jump to a change in the sidebar</span>
            <span class="kbd-fixed"><Kbd keys={['⌘', '1']} /><span class="muted small">to</span><Kbd keys={['⌘', '9']} /></span>
          </div>
        {/if}
      </div>
    {/each}
  </section>

  {#if dev}
    <section aria-labelledby="s-editors">
      <h2 id="s-editors">Editors</h2>
      <div class="card editors">
        <p class="muted small intro">“Open in editor” picks by the repo’s language: <span class="mono">go.mod</span> is Go, <span class="mono">composer.json</span> PHP, <span class="mono">package.json</span> JavaScript. Files at the repo root win over subfolders.</p>
        {#each languages as lang (lang.id)}
          {@const kind = choiceKind(lang.id)}
          {@const chosen = prefs.editorApps.find((a) => a.id === kind)}
          <div class="editor-row">
            <span class="editor-label">{lang.id === 'other' ? 'Other' : lang.label}
              {#if lang.id === 'other'}<span class="muted small">{lang.label}</span>{/if}
            </span>
            <div class="editor-pick">
              <Picker value={kind} label="{lang.label} editor" placeholder="Choose an editor" mono={false}
                      options={[
                        ...prefs.editorApps.filter((a) => a.installed).map((a) => ({ value: a.id, label: a.name })),
                        ...(chosen && !chosen.installed ? [{ value: chosen.id, label: `${chosen.name} (not installed)` }] : []),
                        { value: 'cmd', label: 'Custom command…' },
                      ]}
                      onchange={(v) => onPick(lang.id, v)} />
              {#if kind === 'cmd'}
                <input class="input mono" aria-label="{lang.label} editor command" placeholder={lang.id === 'other' ? 'blank: code' : 'e.g. cursor'}
                  bind:value={commands[lang.id]} onchange={() => setEditor(lang.id, `cmd:${commands[lang.id] ?? ''}`)}
                  onkeydown={(e) => e.key === 'Enter' && setEditor(lang.id, `cmd:${commands[lang.id] ?? ''}`)} />
              {/if}
              {#if chosen && !chosen.installed}<span class="warn small">not installed: falls back to Other</span>{/if}
              {@render tick(`editor-${lang.id}`)}
            </div>
          </div>
        {/each}
      </div>
    </section>
  {/if}


  <section aria-labelledby="s-notifications">
    <h2 id="s-notifications">Notifications</h2>
    <div class="card general">
      {#if notifyStatus && !notifyStatus.available}
        <p class="muted small intro">Notifications need the installed app; this build can't send them.</p>
      {:else if notifyStatus && !notifyStatus.allowed}
        <div class="triage-test">
          <span class="warn small">macOS isn't letting Tandem notify you.</span>
          <button class="btn small" onclick={allowNotifications}>{notifyRefused ? 'Open System Settings' : 'Allow notifications'}</button>
        </div>
      {/if}
      <p class="muted small intro">Sent while you're elsewhere. Changes are rechecked on GitHub every few minutes, and the one on screen every minute.</p>
      {#each notifyKinds as k (k.id)}
        <label class="choice">
          <input type="checkbox" checked={prefs.settings.notify[k.id]} onchange={(e) => setNotify(k.id, e.currentTarget.checked)} />
          {k.label}
        </label>
      {/each}
      <div class="triage-test">
        <button class="btn small" disabled={!notifyStatus?.allowed || notifyTest.running} onclick={testNotification}>Send a test notification</button>
        {#if notifyTest.text}
          <span class="small" class:ok={notifyTest.ok} class:warn={!notifyTest.ok && !notifyTest.running} class:muted={notifyTest.running} role="status">{notifyTest.text}</span>
        {/if}
      </div>
      <p class="muted small intro">
        Banners, sounds and Focus are set in macOS:
        <button class="link" onclick={() => api.openNotificationSettings().catch((e) => (prefs.error = errorText(e)))}>System Settings → Notifications → Tandem</button>.
      </p>
    </div>
  </section>

  {#if dev}
    <section aria-labelledby="s-triage">
      <h2 id="s-triage">Merge train triage</h2>
      <div class="card general">
        <label class="choice">
          <input type="checkbox" checked={prefs.settings.triage.enabled} onchange={(e) => saveTriage({ enabled: e.currentTarget.checked })} />
          When a leg's CI fails, ask a local model whether it's flaky and rerun it if so
        </label>
        {#if prefs.settings.triage.enabled}
          <label class="setting">
            <span class="muted">Ollama model {@render tick('triage-model')}</span>
            <input class="input mono" placeholder="nimble" value={prefs.settings.triage.model}
              onchange={(e) => saveTriage({ model: e.currentTarget.value }, 'triage-model')} />
          </label>
          <label class="setting">
            <span class="muted">Ollama server {@render tick('triage-url')}</span>
            <input class="input mono" placeholder="http://localhost:11434" value={prefs.settings.triage.url}
              onchange={(e) => saveTriage({ url: e.currentTarget.value }, 'triage-url')} />
          </label>
          <label class="setting">
            <span class="muted">Rerun only when at least this sure {@render tick('triage-sure')}</span>
            <span class="unit">
              <input class="input mono" type="number" min="50" max="100" step="5" value={Math.round(prefs.settings.triage.minConfidence * 100)}
                onchange={(e) => saveTriage({ minConfidence: e.currentTarget.valueAsNumber / 100 }, 'triage-sure')} />
              <span class="muted">%</span>
            </span>
          </label>
          <label class="setting">
            <span class="muted">Reruns per leg {@render tick('triage-retries')}</span>
            <input class="input mono" type="number" min="1" max="3" step="1" value={prefs.settings.triage.retries}
              onchange={(e) => saveTriage({ retries: e.currentTarget.valueAsNumber }, 'triage-retries')} />
          </label>
          <div class="triage-test">
            <button class="btn small" disabled={triageTest.running} onclick={testTriage}>Test connection</button>
            {#if triageTest.text}
              <span class="small" class:ok={triageTest.ok} class:warn={!triageTest.ok && !triageTest.running} class:muted={triageTest.running}
                role="status">{triageTest.text}</span>
            {/if}
          </div>
        {/if}
      </div>
    </section>
  {/if}

  {#if !prefs.sandboxed}
  <section aria-labelledby="s-updates">
    <h2 id="s-updates">Updates</h2>
    <div class="card updates">
      <div class="update-head">
        <div class="stack">
          <span class="version">Tandem <span class="mono">{prefs.version || '…'}</span></span>
          <span class="small" class:ok={prefs.update?.newer || prefs.install.phase === 'ready'} class:warn={!!prefs.updateError && !prefs.update} class:muted={!prefs.update?.newer && prefs.install.phase !== 'ready'} role="status">
            {#if prefs.install.phase === 'ready'}{prefs.install.version} is installed. Restart to start using it.
            {:else if prefs.install.phase === 'installing'}Installing {prefs.install.version}…
            {:else if prefs.updateChecking}Checking for updates…
            {:else if prefs.update?.newer}{prefs.update.version} is available.
            {:else if prefs.update}Up to date{prefs.version === 'dev' ? ' (dev build)' : ''}{prefs.updateCheckedAt ? ` · checked ${new Date(prefs.updateCheckedAt).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}` : ''}
            {:else if prefs.updateError}Couldn't check for updates: {prefs.updateError}
            {:else}Checking for updates…{/if}
          </span>
        </div>
        <div class="update-actions">
          {#if prefs.update?.newer && prefs.install.phase !== 'ready'}
            <button class="link small" onclick={() => api.openURL(prefs.update!.url)}>What's new</button>
          {/if}
          {#if prefs.install.phase === 'ready'}
            <button class="btn small primary" onclick={restartToUpdate}>Restart to update</button>
          {:else if prefs.install.phase === 'installing'}
            <button class="btn small" disabled><Icon name="running" size={14} spin />Installing</button>
          {:else if prefs.update?.newer}
            <button class="btn small primary" onclick={installUpdate}>Update now</button>
          {:else}
            <button class="btn small" disabled={prefs.updateChecking} onclick={checkUpdate}><Icon name="refresh" size={14} spin={prefs.updateChecking} />Check for updates</button>
          {/if}
        </div>
      </div>
      {#if prefs.install.phase === 'installing' && prefs.install.line}
        <div class="mono small muted install-line">{prefs.install.line}</div>
      {:else if prefs.install.phase === 'failed' || (prefs.install.phase === 'ready' && prefs.install.line)}
        <div class="install-error">
          <span class="small warn">{prefs.install.line}</span>
          {#if prefs.install.phase === 'failed'}
            <span class="small muted">You can also run <button class="link mono" title="Copy" onclick={copyUpgrade}>{upgradeCommand}</button>{copiedUpgrade ? ' · copied' : ''} in Terminal.</span>
          {/if}
        </div>
      {/if}
      <label class="choice auto">
        <input type="checkbox" checked={prefs.settings.autoUpdate} onchange={(e) => saveSettings({ autoUpdate: e.currentTarget.checked })} />
        <span class="stack">
          <span>Install updates automatically</span>
          <span class="small muted">New versions install in the background and take effect when Tandem restarts.</span>
        </span>
      </label>
    </div>
  </section>
  {/if}

  <section aria-labelledby="s-about">
    <h2 id="s-about">About</h2>
    <div class="card about">
      <div class="about-row"><span class="muted">Settings file</span><span class="mono path selectable">{prefs.path}</span></div>
      <div class="about-row"><span class="muted">Change records</span><span class="mono path selectable">{prefs.home}</span></div>
      <div class="about-row">
        <span class="muted">Setup checklist</span>
        <span><button class="btn small" onclick={() => navigate({ name: 'setup' })}>Open</button></span>
      </div>
    </div>
  </section>
</div>

{#snippet tick(key: string)}
  {#if saved === key}<span class="saved small" transition:fade={{ duration: 150, easing: quintOut }}><Icon name="tick" size={12} />Saved</span>{/if}
{/snippet}

<style>
  .page { padding: 0 calc(32px - var(--scrollbar)) 40px 32px; display: flex; flex-direction: column; gap: 28px; max-width: 1000px; }
  header { padding-top: 28px; }
  h1 { margin: 4px 0 0; font-family: var(--display); font-weight: 700; font-size: 30px; }
  h2 { margin: 0 0 12px; font-size: 15px; font-weight: 600; }
  .small { font-size: 12px; }
  /* A band of page colour that fades at its foot, so cards dissolve under the links instead of being cut. */
  .pinned {
    position: sticky; top: 0; z-index: 5; display: flex; flex-direction: column; align-items: flex-start; gap: 8px;
    margin: -24px -8px -26px; padding: 10px 8px 16px; pointer-events: none;
    background: linear-gradient(var(--bg) calc(100% - 16px), transparent);
  }
  .pinned > * { pointer-events: auto; }
  .jump {
    display: flex; gap: 2px; padding: 3px; border-radius: 10px; max-width: 100%; overflow-x: auto; scrollbar-width: none; position: relative;
    background: var(--panel); border: 1px solid var(--line-2); box-shadow: 0 6px 20px color-mix(in srgb, var(--shadow) 35%, transparent);
  }
  .jump button {
    flex-shrink: 0; white-space: nowrap; min-height: 26px; padding: 0 10px; border: 0; border-radius: 7px; background: transparent;
    color: var(--text-2); font: inherit; font-size: 12.5px; cursor: pointer; transition: transform 160ms var(--ease-out);
  }
  .jump button:hover { background: var(--hover); color: var(--text); }
  .jump button[aria-current] { background: var(--selected); color: var(--text); }
  .jump button:active { transform: scale(0.97); }
  section { scroll-margin-top: 64px; }
  .saved { display: inline-flex; align-items: center; gap: 4px; margin-left: 6px; color: var(--ok-text); font-weight: 400; }
  .banner { padding: 10px 14px; border-radius: 10px; background: var(--warn-bg); border: 1px solid var(--warn-border); color: var(--warn-text); font-size: 13px; }
  .section-head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px; }
  .section-head h2 { margin: 0; }
  .card { padding: 16px 18px; background: var(--panel); border: 1px solid var(--line); border-radius: 12px; }
  .account { display: flex; align-items: center; gap: 14px; }
  .stack { display: flex; flex-direction: column; gap: 2px; }
  .name { font-size: 15px; font-weight: 600; }
  .account > .btn { margin-left: auto; }
  .note { margin-left: auto; text-align: right; max-width: 340px; line-height: 1.5; }
  .note .mono, .muted .mono { white-space: nowrap; }

  .themes { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; }
  .theme {
    display: flex; flex-direction: column; gap: 10px; padding: 10px; border-radius: 14px; text-align: left;
    background: var(--panel); border: 1px solid var(--line); cursor: pointer; color: var(--text);
  }
  .theme, .app-icon, .mode { transition: transform 160ms var(--ease-out); }
  .theme:active, .app-icon:active, .mode:active { transform: scale(0.98); }
  @media (prefers-reduced-motion: reduce) {
    .jump button:active, .theme:active, .app-icon:active, .mode:active { transform: none; }
  }
  .theme:hover { border-color: var(--line-2); }
  .theme.on { border-color: var(--accent); box-shadow: 0 0 0 1px var(--accent); }
  .theme-label { display: flex; flex-direction: column; gap: 2px; padding: 0 4px 2px; font-size: 14px; }
  .preview { display: flex; height: 96px; border-radius: 9px; overflow: hidden; border: 1px solid var(--line); background: var(--bg); }
  .p-nav { width: 30%; background: var(--nav); border-right: 1px solid var(--line); display: flex; flex-direction: column; gap: 7px; padding: 12px 8px; }
  .p-main { flex: 1; display: flex; flex-direction: column; gap: 7px; padding: 10px; }
  .p-line { height: 5px; border-radius: 3px; background: var(--line-2); flex: 1; }
  .p-nav .p-line { flex: none; }
  .p-line.short { width: 60%; }
  .p-title { height: 8px; width: 55%; border-radius: 3px; background: var(--text); }
  .p-row { display: flex; align-items: center; gap: 6px; padding: 5px 6px; border-radius: 5px; background: var(--panel); border: 1px solid var(--line); }
  .p-row.warnrow { background: var(--warn-row); }
  .p-dot { width: 7px; height: 7px; border-radius: 4px; flex-shrink: 0; }
  .p-dot.ok { background: var(--ok); }
  .p-dot.warn { background: var(--warn); }
  .p-button { margin-top: auto; align-self: flex-end; width: 34%; height: 11px; border-radius: 4px; background: var(--accent); }

  h3 { margin: 22px 0 10px; font-size: 13px; font-weight: 600; }
  .icons { display: flex; flex-wrap: wrap; gap: 10px; }
  .app-icon {
    display: flex; flex-direction: column; align-items: center; gap: 4px; width: 92px; padding: 8px 6px; border-radius: 12px;
    background: var(--panel); border: 1px solid var(--line); cursor: pointer; color: var(--text);
  }
  .app-icon:hover { border-color: var(--line-2); }
  .app-icon.on { border-color: var(--accent); box-shadow: 0 0 0 1px var(--accent); }
  .app-icon img { width: 64px; height: 64px; }

  .keys { display: flex; flex-direction: column; gap: 4px; margin-bottom: 12px; }
  .keys .eyebrow { margin-bottom: 6px; }
  .key-row { display: flex; align-items: center; gap: 10px; min-height: 40px; padding: 0 8px; border-radius: 8px; }
  .key-row.recording { background: var(--accent-bg); }
  .key-row.fixed { color: var(--text-2); }
  .kbd-btn { display: inline-flex; align-items: center; min-height: 30px; padding: 2px 6px; border: 1px dashed transparent; border-radius: 6px; background: none; color: inherit; cursor: pointer; }
  .kbd-btn:hover, .recording .kbd-btn { border-color: var(--line-2); }
  /* Inset like .kbd-btn's padding and border, so every row's keys end at the same edge. */
  .kbd-fixed { display: inline-flex; align-items: center; gap: 8px; padding: 0 7px; }
  .grow { flex: 1; }

  .general { display: flex; flex-direction: column; gap: 18px; }
  .editors { display: flex; flex-direction: column; gap: 4px; }
  .editors .intro { margin: 0 0 8px; line-height: 1.5; }
  .editors .intro .mono { white-space: nowrap; }
  .editor-row { display: grid; grid-template-columns: 220px minmax(0, 1fr); gap: 16px; align-items: center; min-height: 48px; }
  .editor-label { display: flex; flex-direction: column; gap: 2px; font-size: 14px; }
  .editor-pick { display: flex; align-items: center; gap: 10px; }
  .editor-pick :global(.picker-trigger) { width: 240px; min-height: 36px; }
  .editor-pick .input.mono { flex: 0 1 220px; min-width: 0; }
  fieldset.field { border: 0; margin: 0; padding: 0; }
  legend { font-size: 13px; color: var(--text-2); margin-bottom: 8px; }
  .choices { display: flex; gap: 18px; }
  .triage-test { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
  .setting { display: grid; grid-template-columns: 240px minmax(0, 320px); align-items: center; gap: 12px; font-size: 13px; }
  .setting :global(.picker-trigger) { width: 100%; }
  @media (max-width: 640px) { .setting { grid-template-columns: 1fr; gap: 6px; } }
  .choice { display: flex; align-items: center; gap: 8px; font-size: 14px; cursor: pointer; }
  .choice:has(.stack) { align-items: flex-start; }
  .choice:has(.stack) input { margin-top: 2px; }
  .unit { display: flex; align-items: center; gap: 8px; }
  .unit .input { width: 90px; }

  .intro { margin: 0; line-height: 1.5; }
  .link { border: 0; background: none; padding: 0; color: var(--accent-text); cursor: pointer; }
  .link:hover { color: var(--link-hover); }
  .modes { border: 0; margin: 0 0 12px; padding: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; }
  .mode { display: flex; gap: 12px; align-items: flex-start; padding: 16px; border-radius: 12px; background: var(--panel); border: 1px solid var(--line); cursor: pointer; }
  .mode.on { background: var(--accent-bg); border-color: var(--accent); }
  .mode input { margin: 3px 0 0; }
  .mode-name { font-weight: 500; font-size: 14px; }
  .mode .small { line-height: 1.5; }
  .statuses { display: flex; flex-direction: column; gap: 10px; font-size: 14px; }
  .sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
  .roots { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
  .roots li { display: flex; align-items: center; gap: 10px; min-height: 36px; padding: 0 4px 0 10px; border: 1px solid var(--line); border-radius: 8px; font-size: 13px; }
  .roots li .grow { min-width: 0; overflow-wrap: anywhere; }
  .updates { display: flex; flex-direction: column; gap: 14px; }
  .update-head { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
  .version { font-size: 15px; font-weight: 600; }
  .version .mono { font-weight: 500; }
  .update-actions { display: flex; align-items: center; gap: 14px; flex-shrink: 0; }
  .install-line { overflow-wrap: anywhere; padding: 8px 10px; border-radius: 8px; background: var(--nav); }
  .install-error { display: flex; flex-direction: column; gap: 4px; }
  .auto { padding-top: 14px; border-top: 1px solid var(--line); }
  .about { display: flex; flex-direction: column; font-size: 13px; padding-top: 6px; padding-bottom: 6px; }
  .about-row { display: grid; grid-template-columns: 180px minmax(0, 1fr); gap: 12px; align-items: center; min-height: 40px; }
  .about-row + .about-row { border-top: 1px solid var(--line); }
  .path { font-size: 12px; color: var(--text-2); overflow-wrap: anywhere; }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .banner { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .preview { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .p-row { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .roots li { border: 2px solid var(--line); }
  /* Settings' section links: an outlined tray of bold tabs. */
  :global(html[data-theme='brutal']) .jump {
    border: 2px solid var(--line);
    border-radius: 8px;
    box-shadow: 3px 3px 0 var(--line);
  }
  /* Bold labels are wider: tighter padding keeps the bar on one line at a normal window size. */
  :global(html[data-theme='brutal']) .jump button {
    padding: 0 7px;
    font-weight: 700;
    color: var(--line);
  }
  :global(html[data-theme='brutal']) .jump button:hover {
    background: var(--hover);
  }
  :global(html[data-theme='brutal']) .jump button[aria-current] {
    background: var(--selected);
    box-shadow: inset 0 0 0 2px var(--line);
  }
</style>
