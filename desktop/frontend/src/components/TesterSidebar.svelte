<script lang="ts">
  import { app, navigate } from '@lib/state.svelte'
  import { prefs, shortcutFor } from '@lib/settings.svelte'
  import { keycaps } from '@lib/keys'
  import { onDestroy } from 'svelte'
  import { finish, tester } from '@lib/tester.svelte'
  import { ago } from '@lib/format'
  import { isKey } from '@lib/jira'
  import Icon from './Icon.svelte'
  import Avatar from './Avatar.svelte'

  const sessions = $derived(tester.state.sessions)
  // Only the open change's status is loaded, so only it shows commits to pull.
  const behind = (key: string) => (tester.statusKey === key ? tester.status.reduce((n, s) => n + s.behind, 0) : 0)
  const readyCount = $derived(tester.queue?.items.length ?? 0)
  let now = $state(Date.now())
  const clock = setInterval(() => (now = Date.now()), 30_000)
  onDestroy(() => clearInterval(clock))

  // Going back with no result recorded asks by a second click: the ticket stays where it is in Jira.
  let confirming = $state('')
  let disarm: ReturnType<typeof setTimeout> | undefined
  onDestroy(() => clearTimeout(disarm))
  async function backToMain(key: string) {
    const s = tester.state.sessions.find((x) => x.key === key)
    if (s && !s.verdict && s.repos.length && isKey(key) && confirming !== key) {
      confirming = key
      clearTimeout(disarm)
      disarm = setTimeout(() => (confirming = ''), 5000)
      return
    }
    confirming = ''
    if ((await finish(key)) && app.route.name === 'test' && app.route.id === key) navigate({ name: 'ready' })
  }
</script>

<nav>
  <div class="top" style="--wails-draggable: drag"></div>

  <div class="group">
    <button class="item" class:active={app.route.name === 'ready'} onclick={() => navigate({ name: 'ready' })}>
      <Icon name="check" />
      <span class="grow">Ready to test</span>
      {#if readyCount > 0}<span class="badge">{readyCount}</span>{/if}
    </button>
    <button class="item" class:active={app.route.name === 'recent'} onclick={() => navigate({ name: 'recent' })}>
      <Icon name="clock" />
      <span class="grow">Recently tested</span>
    </button>
  </div>

  <div class="group">
    <div class="eyebrow label">Testing now</div>
    {#if sessions.length > 1}
      <div class="many">
        {#each sessions as current (current.key)}
          {@const checks = current.checks ?? []}
          {@const checked = checks.filter((c) => c.done).length}
          {@const pull = behind(current.key)}
          {@const out = current.repos.length > 0}
          <div class="row" class:active={app.route.name === 'test' && app.route.id === current.key}>
            <button class="row-open" onclick={() => navigate({ name: 'test', id: current.key })}>
              <span class="now-id"><span class="dot"></span><span class="mono grow">{current.key}</span><span class="mono elapsed">{ago(current.started, now)}</span></span>
              {#if current.title}<span class="row-title">{current.title}</span>{/if}
              <span class="small muted row-status">
                {#if confirming === current.key}<span class="warn">No result recorded · click again</span>{:else if pull > 0}<span class="warn">{pull} to pull</span>{:else if out}{current.repos.length} repo{current.repos.length === 1 ? '' : 's'}{:else}nothing checked out{/if}{#if checks.length && confirming !== current.key}{` · ${checked}/${checks.length} checks`}{/if}
              </span>
            </button>
            <button class="icon-btn row-back" class:warn={confirming === current.key} disabled={!!tester.finishing || tester.recording === current.key} onclick={() => backToMain(current.key)}
              aria-label="{confirming === current.key ? 'No result recorded, go back anyway' : out ? 'Back to main' : 'Stop testing'}: {current.key}" title={confirming === current.key ? 'No result recorded: click again to go back anyway' : out ? 'Back to main' : 'Stop testing'}>
              <Icon name={out ? 'refresh' : 'close'} size={14} spin={tester.finishing === current.key} />
            </button>
          </div>
        {/each}
      </div>
    {:else}
      {#each sessions as current (current.key)}
        {@const checks = current.checks ?? []}
        {@const checked = checks.filter((c) => c.done).length}
        {@const pull = behind(current.key)}
        {@const out = current.repos.length > 0}
        <div class="now" class:active={app.route.name === 'test' && app.route.id === current.key}>
          <button class="now-open" onclick={() => navigate({ name: 'test', id: current.key })}>
            <span class="now-id"><span class="dot"></span><span class="mono grow">{current.key}</span><span class="mono elapsed">{ago(current.started, now)}</span></span>
            {#if current.title}<span class="now-title">{current.title}</span>{/if}
            {#if pull > 0}
              <span class="small warn">{pull} new commit{pull === 1 ? '' : 's'} to pull</span>
            {:else if out}
              <span class="small ok-text">{current.repos.length} repo{current.repos.length === 1 ? '' : 's'} on {current.key}</span>
            {:else}
              <span class="small muted">Nothing checked out</span>
            {/if}
            {#if checks.length}
              <span class="small muted">{checked} of {checks.length} checks</span>
              <span class="progress" aria-hidden="true"><span style:transform="scaleX({checked / checks.length})"></span></span>
            {/if}
          </button>
          <button class="btn small back" class:warn={confirming === current.key} title={confirming === current.key ? 'No result recorded: click again to go back anyway' : undefined} disabled={!!tester.finishing || tester.recording === current.key} onclick={() => backToMain(current.key)}>
            {#if confirming === current.key}<Icon name="refresh" size={14} />Skip the result?{:else if out}<Icon name="refresh" size={14} spin={tester.finishing === current.key} />Back to main{:else}<Icon name="close" size={14} spin={tester.finishing === current.key} />Stop testing{/if}
          </button>
        </div>
      {:else}
        <div class="idle">
          <span class="dot"></span>
          <span>Nothing checked out. Your repos are on their main branches.</span>
        </div>
      {/each}
    {/if}
  </div>

  <div class="account">
    <button class="who" onclick={() => navigate({ name: 'settings' })} aria-label="Account and settings">
      <Avatar account={prefs.account} size={28} />
      <span class="who-text">
        {#if prefs.account && !prefs.account.error}
          <span class="who-name">{prefs.account.name || prefs.account.login}</span>
          <span class="who-login mono"><span class="mode">Tester</span> · @{prefs.account.login}</span>
        {:else}
          <span class="who-name">Not signed in</span>
          <span class="who-login"><span class="mode mono">Tester</span> · <span class="warn">{prefs.account?.error ? 'run gh auth login' : 'checking gh…'}</span></span>
        {/if}
      </span>
    </button>
    <button class="icon-btn gear" class:active={app.route.name === 'settings'} onclick={() => navigate({ name: 'settings' })}
      aria-label="Settings" title="Settings ({keycaps(shortcutFor('settings')).join('')})">
      <Icon name="settings" />
    </button>
  </div>
</nav>

<style>
  nav {
    width: 256px; flex-shrink: 0; height: 100%; background: var(--nav); border-right: 1px solid var(--line);
    display: flex; flex-direction: column; gap: 20px; padding: 0 12px 16px; overflow: hidden;
  }
  .top { height: 52px; flex-shrink: 0; margin: 0 -12px; }
  .group { display: flex; flex-direction: column; gap: 2px; }
  .label { padding: 0 10px 8px; }
  .item {
    display: flex; align-items: center; gap: 10px; min-height: 36px; padding: 0 10px; border: 0; border-radius: 8px;
    background: transparent; color: var(--text-2); text-align: left; cursor: pointer;
  }
  .item:hover { background: var(--panel); }
  .item.active { background: var(--selected); color: var(--text); }
  .grow { flex: 1; }
  .badge { font-family: var(--mono); font-size: 12px; background: var(--accent); color: var(--on-accent); border-radius: 10px; padding: 0 7px; }
  .small { font-size: 12px; }
  .ok-text { color: var(--ok-text); }
  .dot { width: 8px; height: 8px; border-radius: 4px; background: var(--ok); flex-shrink: 0; }
  .idle {
    display: flex; gap: 10px; align-items: flex-start; padding: 12px; border-radius: 10px; border: 1px dashed var(--line-2);
    font-size: 13px; color: var(--muted); line-height: 1.45;
  }
  .idle .dot { margin-top: 5px; }
  .now { display: flex; flex-direction: column; gap: 8px; padding: 12px; border-radius: 10px; background: var(--ok-bg); border: 1px solid var(--ok-border); }
  .now.active { box-shadow: 0 0 0 1px var(--ok-border); }
  .now, .row { transition: transform 160ms var(--ease-out); }
  .now:has(> .now-open:active), .row:has(> .row-open:active) { transform: scale(0.98); }
  .now-open { display: flex; flex-direction: column; gap: 4px; border: 0; background: none; padding: 0; color: var(--text); text-align: left; cursor: pointer; font: inherit; }
  .now-id { display: flex; gap: 8px; align-items: center; font-size: 12px; color: var(--ok-text); }
  .now-title { font-size: 14px; line-height: 1.3; }
  .back { justify-content: center; }
  .many { display: flex; flex-direction: column; padding: 4px; border-radius: 10px; background: var(--ok-bg); border: 1px solid var(--ok-border); }
  .row { position: relative; padding: 8px 10px; border-radius: 7px; }
  .row + .row { border-top: 1px solid var(--ok-border); border-radius: 0 0 7px 7px; }
  .row.active { background: var(--selected); }
  .row-open { width: 100%; display: flex; flex-direction: column; gap: 2px; border: 0; background: none; padding: 0; color: var(--text); text-align: left; cursor: pointer; font: inherit; }
  .row-title { font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row-status { padding-right: 26px; }
  /* On the status line, so the title gets the row's full width. */
  .row-back { position: absolute; right: 4px; bottom: 4px; width: 26px; height: 26px; color: var(--muted); }
  .row-back:hover:not(:disabled) { color: var(--text); }
  .elapsed { color: var(--muted); font-size: 11px; }
  .progress { height: 4px; border-radius: 2px; background: var(--line); overflow: hidden; }
  .progress > span { display: block; height: 100%; background: var(--ok); transform-origin: left; transition: transform 300ms var(--ease-out); }
  @media (prefers-reduced-motion: reduce) {
    .progress > span, .now, .row { transition: none; }
    .now:has(> .now-open:active), .row:has(> .row-open:active) { transform: none; }
  }
  .account {
    margin: auto -12px -16px; padding: 10px 12px 12px; display: flex; align-items: center; gap: 4px;
    border-top: 1px solid var(--line); background: var(--nav);
  }
  .who {
    flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; padding: 6px 8px;
    border: 0; border-radius: 8px; background: transparent; color: var(--text); text-align: left; cursor: pointer;
  }
  .who:hover { background: var(--panel); }
  .who-text { display: flex; flex-direction: column; min-width: 0; line-height: 1.3; }
  .who-name, .who-login { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .who-name { font-size: 13px; font-weight: 500; }
  .who-login { font-size: 11.5px; color: var(--muted); }
  .mode { color: var(--ok-text); }
  .gear { width: 34px; height: 34px; }
  .gear.active { background: var(--selected); color: var(--text); }
  /* Tester sidebar: the "Testing now" cards. */
  :global(html[data-theme='brutal']) nav :is(.now, .many) {
    border: 2px solid var(--line);
    border-radius: 8px;
    box-shadow: 4px 4px 0 var(--line);
  }
  :global(html[data-theme='brutal']) nav .now.active {
    box-shadow: inset 0 0 0 2px var(--line), 4px 4px 0 var(--line);
  }
  :global(html[data-theme='brutal']) nav .now:has(> .now-open:active) {
    transform: translate(2px, 2px);
    box-shadow: 2px 2px 0 var(--line);
  }
  :global(html[data-theme='brutal']) nav .many .row + .row {
    border-top: 2px solid var(--line);
  }
  :global(html[data-theme='brutal']) nav .idle {
    border: 2px dashed var(--line);
    border-radius: 8px;
  }
</style>
