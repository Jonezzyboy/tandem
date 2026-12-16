<script module lang="ts">
  // An unrecorded verdict note and attachments by ticket, kept when the page changes.
  const unrecorded = new Map<string, { note: string; files: { name: string; data: string; url: string; image: boolean }[] }>()
</script>

<script lang="ts">
  import { onDestroy, onMount, untrack } from 'svelte'
  import { fly, scale } from 'svelte/transition'
  import { enter, pop } from '@lib/motion'
  import { api, errorText } from '@lib/api'
  import { app, navigate } from '@lib/state.svelte'
  import { buildEach, buildKey, finish, loadBuilds, loadStatus, pullLatest, runBuild, saveChecks, session as sessionOf, startTest, stopBuild, tester, verdict } from '@lib/tester.svelte'
  import { ago, shortRepo } from '@lib/format'
  import { isKey } from '@lib/jira'
  import { fail } from '@lib/state.svelte'
  import type { BuildTarget, PlanRepo, TestCheck, TesterPlan, TestPR, TestStep, VerdictOption } from '@lib/types'
  import Description from './Description.svelte'
  import Icon from './Icon.svelte'


  let { id }: { id: string } = $props()

  let plan = $state<TesterPlan | null>(null)
  let planError = $state('')
  // The checklist to start with, edited before testing begins.
  let draft = $state<TestCheck[] | null>(null)
  async function load() {
    planError = ''
    try {
      plan = await api.testerPlan(id)
      draft ??= [...plan.checklist]
    } catch (e) {
      planError = errorText(e)
    }
  }
  onMount(load)

  const session = $derived(sessionOf(id))
  const starting = $derived(tester.starting === id)
  // A start that left some repos behind stays on screen until dismissed.
  let lastSteps = $state<TestStep[] | null>(null)

  const usable = $derived(plan ? plan.repos.filter((r) => r.cloned || plan!.cloneRoot) : [])
  const uncloneable = $derived(plan ? plan.repos.filter((r) => !r.cloned && !plan!.cloneRoot) : [])
  const dirty = $derived(usable.filter((r) => r.cloned && r.dirty > 0 && r.current !== r.branch))
  // Repos another change under test holds, which testing this one switches.
  const held = $derived(usable.filter((r) => r.testing))
  const heldBy = $derived([...new Set(held.map((r) => r.testing))].map((key) => ({ key, repos: held.filter((r) => r.testing === key) })))
  // While testing, repos of this change not under test: taken by another
  // change since, or never switched.
  const notUnderTest = $derived(session ? usable.filter((r) => !session.repos.some((s) => s.name === r.name)) : [])
  const away = $derived(notUnderTest.filter((r) => r.testing))
  const unswitched = $derived(notUnderTest.filter((r) => !r.testing))
  let setAside = $state(true)

  const title = $derived(plan?.ticket.summary || session?.title || '')
  const url = $derived(plan?.ticket.url || session?.url || '')

  async function test(repos = usable) {
    if (!plan) return
    lastSteps = null
    const steps = await startTest(id, title, url, repos.map((r) => ({ name: r.name, branch: r.branch })), setAside && dirty.length > 0, draft ?? [])
    if (steps.some((s) => !s.ok)) lastSteps = steps
    load()
  }

  // While testing, origin is checked for new commits every minute.
  // Skipped while another git operation runs in the repos: two fetches at once fight over git's ref lock.
  const tick = setInterval(() => { if (session && !tester.pulling && !tester.finishing && !tester.starting && !tester.recording) loadStatus(id) }, 60_000)
  onDestroy(() => clearInterval(tick))
  // A boolean, so a refreshed session object doesn't refetch.
  const testing = $derived(!!session)
  $effect(() => {
    if (testing) untrack(() => {
      loadStatus(id)
      loadBuilds(id)
    })
  })

  // The build whose output is open, by buildKey.
  let openLog = $state('')
  function buildState(t: BuildTarget): { text: string; tone: string } {
    const b = tester.builds[buildKey(t)]
    if (!b) return { text: 'not built since switching', tone: 'muted' }
    if (b.running) return { text: 'building…', tone: 'muted' }
    if (!b.ok) return { text: b.error === 'stopped' ? 'stopped' : `failed${b.error ? `: ${b.error}` : ''}`, tone: 'warn' }
    if (b.at < (tester.movedAt[t.repo] ?? 0)) return { text: 'built before the latest pull: rebuild', tone: 'warn' }
    return { text: `built ${ago(b.at, now)} ago`, tone: 'ok' }
  }
  const openTarget = $derived(tester.buildTargets.find((t) => buildKey(t) === openLog && tester.builds[openLog]?.lines.length))
  const anyBuilding = $derived(tester.buildTargets.some((t) => tester.builds[buildKey(t)]?.running))
  function scrollEnd(node: HTMLElement, _lines: number) {
    node.scrollTop = node.scrollHeight
    return { update() { node.scrollTop = node.scrollHeight } }
  }

  const status = $derived(Object.fromEntries(tester.status.map((s) => [s.name, s])))
  const behind = $derived(tester.status.filter((s) => s.behind > 0))

  // Going back without a verdict asks first once: the ticket stays where it is in Jira.
  let confirmNoVerdict = $state(false)
  async function backToMain(verdictMsg = '', force = false) {
    if (!force && !verdictMsg && !recorded && ticketed && session?.repos.length && !confirmNoVerdict) {
      confirmNoVerdict = true
      return
    }
    confirmNoVerdict = false
    if ((await finish(id, verdictMsg)) && app.route.name === 'test' && app.route.id === id) navigate({ name: 'ready' })
  }
  const recordingHere = $derived(tester.recording === id)
  let unsticking = $state('')
  async function forget(repo: string) {
    unsticking = repo
    try {
      await api.testerForget(id, repo)
      await backToMain(recorded, true)
    } catch (e) {
      fail(e)
    } finally {
      unsticking = ''
    }
  }
  // A share without a Jira ticket has nothing to move: its result goes to the developer.
  const ticketed = $derived(isKey(id))

  // The ticket's own transitions, offered as the test result.
  let verdicts = $state<VerdictOption[] | null>(null)
  let verdictsError = $state('')
  $effect(() => {
    if (!session || !ticketed || verdicts || verdictsError) return
    api.testerVerdicts(id).then((v) => (verdicts = v)).catch((e) => (verdictsError = errorText(e)))
  })
  function reloadVerdicts() {
    verdicts = null
    verdictsError = ''
    choice = null
  }
  const checks = $derived(session?.checks ?? [])
  const checked = $derived(checks.filter((c) => c.done).length)
  function toggleCheck(i: number) {
    saveChecks(id, checks.map((c, j) => (j === i ? { ...c, done: !c.done } : c)))
  }
  let newCheck = $state('')
  function addCheck() {
    const text = newCheck.trim()
    if (!text) return
    if (session) saveChecks(id, [...checks, { text, done: false }])
    else draft = [...(draft ?? []), { text, done: false }]
    newCheck = ''
  }

  // sections splits a checklist into runs of one group, keeping each check's
  // index in the whole list.
  function sections(list: TestCheck[]): { group: string; items: { c: TestCheck; i: number }[] }[] {
    const out: { group: string; items: { c: TestCheck; i: number }[] }[] = []
    list.forEach((c, i) => {
      const group = c.group ?? ''
      if (out.at(-1)?.group !== group) out.push({ group, items: [] })
      out.at(-1)!.items.push({ c, i })
    })
    return out
  }
  const grouped = (list: TestCheck[]) => list.some((c) => c.group)

  const last = $derived(plan?.last ?? null)
  const newCommits = $derived((plan?.changes ?? []).reduce((n, c) => n + c.commits.length, 0))

  let choice = $state<VerdictOption | null>(null)
  let noteEl = $state<HTMLTextAreaElement>()
  function pick(v: VerdictOption) {
    choice = choice?.id === v.id ? null : v
    if (choice?.outcome === 'failed') noteEl?.focus()
  }
  let moreMoves = $state(false)
  const mainVerdicts = $derived((verdicts ?? []).filter((v) => v.outcome !== 'moved'))
  const otherVerdicts = $derived((verdicts ?? []).filter((v) => v.outcome === 'moved'))
  let withChecks = $state(true)
  const kept = untrack(() => unrecorded.get(id))
  let files = $state<{ name: string; data: string; url: string; image: boolean }[]>(kept?.files ?? [])
  let dropping = $state(false)
  // Files still being read, which recording must wait for.
  let reading = $state(0)
  let pasted = 0
  // Every file crosses to Go as base64 in one call, held several times over on the way.
  const MAX_FILE_MB = 25
  function addFiles(list: FileList | File[] | null | undefined) {
    for (const file of list ?? []) {
      if (file.size > MAX_FILE_MB * 1024 * 1024) {
        fail(`${file.name} is ${Math.round(file.size / 1024 / 1024)} MB: attach files up to ${MAX_FILE_MB} MB, and put longer recordings somewhere shared and link them in the note`)
        continue
      }
      const reader = new FileReader()
      reading++
      reader.onload = () => {
        const url = String(reader.result)
        const name = file.name && file.name !== 'image.png' ? file.name : `screenshot-${++pasted}.png`
        files = [...files, { name, data: url.slice(url.indexOf(',') + 1), url, image: file.type.startsWith('image/') }]
      }
      reader.onerror = () => fail(`Couldn't read ${file.name || 'that file'}: ${reader.error?.message ?? 'unknown error'}`)
      reader.onloadend = () => reading--
      reader.readAsDataURL(file)
    }
  }
  function onPaste(e: ClipboardEvent) {
    const images = [...(e.clipboardData?.files ?? [])].filter((f) => f.type.startsWith('image/'))
    if (images.length) {
      e.preventDefault()
      addFiles(images)
    }
  }
  let note = $state(kept?.note ?? '')
  onDestroy(() => {
    if (note.trim() || files.length) unrecorded.set(id, { note, files: $state.snapshot(files) })
    else unrecorded.delete(id)
  })
  let thenBack = $state(true)
  let justRecorded = $state('')
  let problems = $state<string[]>([])
  const recorded = $derived(justRecorded || (session?.verdict ? `${id} moved to ${session.verdict.to}` : ''))
  // A back to main that left repos behind, kept on this page so it isn't missed.
  const stuck = $derived(session && tester.finished?.key === id && !tester.finished.outcome.done ? tester.finished.outcome.steps.filter((s) => !s.ok) : [])
  const noteLabel = $derived(choice?.outcome === 'failed' ? 'What went wrong?' : choice?.outcome === 'passed' ? 'What did you check? (optional)' : 'Note (optional)')
  const canRecord = $derived(!!choice && (choice.outcome !== 'failed' || note.trim() !== '') && reading === 0)
  const commenting = $derived(note.trim() !== '' || files.length > 0 || (withChecks && checks.length > 0))
  async function record() {
    if (!choice || !canRecord || reading) return
    const res = await verdict({ key: id, id: choice.id, note, withChecks: withChecks && checks.length > 0, files: files.map(({ name, data }) => ({ name, data })) })
    if (!res) {
      // The ticket's moves may have changed under the tester; offer the current ones.
      reloadVerdicts()
      return
    }
    justRecorded = res.message
    problems = res.problems ?? []
    // With a problem the tester stays here to see it, and the files stay to retry in Jira.
    if (problems.length) return
    note = ''
    files = []
    // The page may have closed mid-record and kept these for the next visit.
    unrecorded.delete(id)
    if (thenBack) await backToMain(res.message)
  }

  function prText(pr: TestPR | null): { text: string; tone: string } {
    if (!pr) return { text: 'no open PR', tone: 'muted' }
    if (pr.merged) return { text: `merged into ${pr.branch}`, tone: 'ok' }
    if (pr.fail) return { text: `${pr.fail} failing`, tone: 'warn' }
    if (pr.pending) return { text: 'checks running', tone: 'muted' }
    if (pr.pass) return { text: 'passing', tone: 'ok' }
    return { text: 'no checks', tone: 'muted' }
  }

  function machine(r: PlanRepo): { text: string; tone: string } {
    if (!r.cloned) return plan?.cloneRoot ? { text: 'not cloned yet: Tandem clones it', tone: 'warn' } : { text: 'not cloned, and cloning is off in Settings', tone: 'warn' }
    const parts = [r.current ? `on ${r.current}` : 'detached HEAD']
    if (r.testing) parts.push(`checked out for ${r.testing}`)
    if (r.dirty) parts.push(`${r.dirty} uncommitted file${r.dirty === 1 ? '' : 's'}`)
    else parts.push('clean')
    return { text: parts.join(' · '), tone: r.testing || (r.dirty && r.current !== r.branch) ? 'warn' : 'muted' }
  }

  const progress = $derived(lastSteps ?? Object.values(tester.steps))
  const doneCount = $derived(progress.filter((s) => s.done).length)
  let now = $state(Date.now())
  const clock = setInterval(() => (now = Date.now()), 30_000)
  onDestroy(() => clearInterval(clock))
  const elapsed = $derived(session ? ago(session.started, now) : '')

  const switching = $derived(starting || !!lastSteps)
  const step = $derived(!session || switching ? 0 : recorded ? 3 : choice ? 2 : 1)
  const STEPS = ['Set up', 'Test', 'Verdict']
  let showRepos = $state(false)
  let editing = $state(false)
  const trouble = $derived(tester.status.flatMap((s) => {
    const name = shortRepo(s.name)
    if (s.error) return [`${name}: ${s.error}`]
    if (!s.onBranch) return [`${name} is on ${s.current || 'a detached HEAD'}`]
    if (s.behind) return [`${name} is ${s.behind} behind`]
    return []
  }))
  const built = $derived(tester.buildTargets.filter((t) => buildState(t).tone === 'ok').length)
  const attention = $derived(!session && !switching && (heldBy.length > 0 || (!!plan && !plan.repos.length) || !!plan?.error))
</script>

<div class="page">
  <div class="scroll">
    <header style="--wails-draggable: drag">
      <div class="heading">
        <div class="meta mono">
          {#if url}<button class="link" style="--wails-draggable: no-drag" onclick={() => api.openURL(url)}>{id}<Icon name="external" size={11} /></button>{:else}<span>{id}</span>{/if}
          {#if session}
            <span class="ok-text">testing for {elapsed}</span>
            {#if tester.pullNote.key === id && tester.pullNote.text}<span>{tester.pullNote.text}</span>{/if}
          {:else if plan?.ticket.status}
            <span class="ok-text">{plan.ticket.status}</span>
            {#if plan.ticket.type || plan.ticket.priority}<span>{[plan.ticket.type, plan.ticket.priority].filter(Boolean).join(' · ')}</span>{/if}
            {#if plan.ticket.assignee}<span>{plan.ticket.assignee}</span>{/if}
          {/if}
          {#if last && !session}
            <span class:warn={last.result === 'failed'}>last tested {ago(last.at, now)} ago: {last.result}</span>
          {/if}
        </div>
        <h1>{switching ? `Switching to ${id}` : title || id}</h1>
      </div>
      <div class="actions" style="--wails-draggable: no-drag">
        {#if session && !switching && !recorded}
          {#if confirmNoVerdict}
            <span class="small warn confirm-note" role="status" in:fly={enter()}>No result recorded: {id} stays where it is in Jira. <button class="link small" onclick={() => (confirmNoVerdict = false)}>Keep testing</button></span>
          {/if}
          <button class="btn" class:warn={confirmNoVerdict} disabled={!!tester.finishing || recordingHere} title={recordingHere ? 'Waiting for the result to finish recording' : undefined} onclick={() => backToMain(recorded)}>
            {#if confirmNoVerdict}<Icon name="refresh" />Go back anyway{:else if session?.repos.length}<Icon name="refresh" spin={tester.finishing === id} />Back to main{:else}<Icon name="close" spin={tester.finishing === id} />Stop testing{/if}
          </button>
        {:else if !session && !switching}
          <button class="btn primary big" disabled={!plan || usable.length === 0 || !!tester.starting} onclick={() => test()}>
            <Icon name="branch" />{usable.length > 1 ? `Switch ${usable.length} repos and test` : 'Switch and test'}
          </button>
        {/if}
      </div>
    </header>

    <ol class="steps" aria-label="Steps">
      {#each STEPS as label, i (label)}
        <li class:done={i < step} class:current={i === step} aria-current={i === step ? 'step' : undefined}>
          {#if i}<span class="line" aria-hidden="true"></span>{/if}
          <span class="num">{#if i < step}<span class="pop" in:scale={pop()}><Icon name="check" size={12} /></span>{:else}{i + 1}{/if}</span>{label}
        </li>
      {/each}
    </ol>

    {#if plan?.share && (plan.share.from || plan.share.note)}
      <div class="shared" title="Its repos and branches come from the link">
        <span class="eyebrow shared-from">{plan.share.from ? `From @${plan.share.from}` : 'Shared link'}</span>
        {#if plan.share.note}<span class="shared-note selectable">{plan.share.note}</span>{:else}<span class="small sub">Its repos and branches come from the link.</span>{/if}
      </div>
    {/if}

    {#if planError}
      <div class="note warn selectable"><Icon name="alert" color="var(--warn)" />{planError}</div>
    {/if}

    {#if attention}
      <section class="attention" aria-label="Needs attention">
        <span class="eyebrow">Needs attention</span>
        {#each heldBy as { key, repos } (key)}
          <div class="att-item">
            <Icon name="alert" color="var(--warn)" />
            <span class="grow">{repos.map((r) => shortRepo(r.name)).join(', ')} {repos.length === 1 ? 'is' : 'are'} checked out for <span class="mono">{key}</span>, which you're also testing. Testing {id} switches {repos.length === 1 ? 'it' : 'them'} to {id}'s branch{repos.length === 1 ? '' : 'es'}, and {key} keeps its other repos.</span>
            <button class="btn small" onclick={() => navigate({ name: 'test', id: key })}>Open {key}</button>
          </div>
        {/each}
        {#if plan && !plan.repos.length}
          <div class="att-item"><Icon name="alert" color="var(--warn)" /><span class="grow">No open PR names {id} in its branch or title, and none of your clones has a <span class="mono">{id}</span> branch on origin. If it's already merged, test it on main.</span></div>
        {/if}
        {#if plan?.error}
          <div class="att-item"><Icon name="alert" color="var(--warn)" /><span class="grow selectable">{plan.error}</span></div>
        {/if}
      </section>
    {/if}

    {#if switching}
      <section class="progress" aria-label="Progress">
        <div class="progress-head">
          <span class="eyebrow">{doneCount} of {progress.length} repos {starting ? 'done' : 'finished'}</span>
          <div class="bar" class:bad={progress.some((s) => s.done && !s.ok)}><div style:transform="scaleX({progress.length ? doneCount / progress.length : 0})"></div></div>
        </div>
        {#each progress as s (s.repo)}
          <div class="step">
            {#if !s.done}<Icon name="running" spin color="var(--muted)" />
            {:else if s.ok}<Icon name="check" color="var(--ok)" />
            {:else}<Icon name="x" color="var(--warn)" />{/if}
            <div class="stack">
              <span class="mono">{s.repo}</span>
              <span class="small" class:muted={s.ok || !s.done} class:warn={s.done && !s.ok}>{s.message}</span>
            </div>
            {#if s.sha}<span class="mono small muted">at {s.sha}</span>{/if}
          </div>
        {/each}
      </section>
      <section class="panel narrow">
        <span class="eyebrow">Before you start</span>
        <span class="small sub">Restart anything running from these repos (local services, dev servers) so it picks up the change's code.</span>
      </section>
      {#if lastSteps}
        <div class="row-actions">
          {#if session}
            <button class="btn primary" onclick={() => (lastSteps = null)}>Test with the repos that switched</button>
            <button class="btn" disabled={!!tester.finishing || recordingHere} onclick={() => { lastSteps = null; backToMain('', true) }}>Back to main</button>
          {:else}
            <button class="btn primary" onclick={() => (lastSteps = null)}>Back to the plan</button>
          {/if}
        </div>
      {/if}
    {:else if session}
      {#if away.length}
        <div class="banner">
          <Icon name="branch" />
          <span class="grow">{away.map((r) => shortRepo(r.name)).join(', ')} {away.length === 1 ? 'was' : 'were'} switched to {away.every((r) => r.testing) ? [...new Set(away.map((r) => r.testing))].join(', ') : 'another change'}.</span>
          <button class="btn small" disabled={starting} onclick={() => test(away)}>Check out again</button>
        </div>
      {/if}
      {#if unswitched.length}
        <div class="banner">
          <Icon name="branch" />
          <span class="grow">{unswitched.map((r) => shortRepo(r.name)).join(', ')} didn't switch to {id}'s branch, so {unswitched.length === 1 ? 'it is' : 'they are'} not part of this test.</span>
          <button class="btn small" disabled={starting} onclick={() => test(unswitched)}>Try again</button>
        </div>
      {/if}
      {#if stuck.length}
        <div class="banner stuck" in:fly={enter()}>
          <Icon name="alert" />
          <div class="grow stuck-list">
            {#each stuck as s (s.repo)}
              <div class="stuck-row">
                <span class="grow selectable"><span class="mono">{shortRepo(s.repo)}</span> couldn't go back: {s.message}</span>
                {#if s.reason === 'missing'}
                  <button class="btn small" disabled={unsticking === s.repo} onclick={() => forget(s.repo)}>Forget it</button>
                {/if}
              </div>
            {/each}
          </div>
        </div>
      {/if}

      {#if session.repos.length}
        <section class="repo-card" aria-label="Repos">
          <div class="summary">
            <div class="summary-info">
              <span class="dot" class:bad={trouble.length > 0} class:unknown={!tester.status.length}></span>
              <span>{session.repos.length} repo{session.repos.length === 1 ? '' : 's'} on <span class="mono">{id}</span></span>
              <span class="mono small muted prs">{session.repos.map((r) => { const pr = plan?.repos.find((p) => p.name === r.name)?.pr; return `${shortRepo(r.name)}${pr ? ` #${pr.number}` : ''}` }).join(' · ')}</span>
              {#if trouble.length}<span class="small warn-text">{trouble.join(' · ')}{checked && behind.length ? ' · ticked checks may need redoing' : ''}</span>{:else if tester.statusLoading}<span class="small muted">checking…</span>{/if}
            </div>
            <div class="summary-actions">
              <button class="btn small" class:primary={behind.length > 0} disabled={tester.pulling} onclick={() => pullLatest(id)} title="Bring every repo under test up to origin's latest">
                <Icon name="sync" size={14} spin={tester.pulling} />Pull latest
              </button>
              <button class="btn small" aria-expanded={showRepos} onclick={() => (showRepos = !showRepos)}>Details<span class="chev" class:open={showRepos}><Icon name="chevron-down" size={14} /></span></button>
            </div>
          </div>
          {#if showRepos}
            <div class="repos inset">
              <div class="row head eyebrow"><div>Repo</div><div>PR</div><div>On your machine</div></div>
              {#each session.repos as r (r.name)}
                {@const st = status[r.name]}
                {@const pr = plan?.repos.find((p) => p.name === r.name)?.pr ?? null}
                {@const ci = prText(pr)}
                <div class="row" class:warnrow={st && (!st.onBranch || st.behind > 0 || st.error)}>
                  <span class="mono">{r.name}</span>
                  <div>{#if pr}<button class="link mono" onclick={() => api.openURL(pr.url)}>#{pr.number}</button> {/if}<span class={ci.tone}>{pr ? '· ' : ''}{ci.text}</span></div>
                  {#if !st}
                    <span class="muted">{tester.statusLoading ? 'checking…' : '—'}</span>
                  {:else if st.error}
                    <span class="warn">{st.error}</span>
                  {:else if !st.onBranch}
                    <span class="warn">on {st.current || 'a detached HEAD'}, not {st.branch}</span>
                  {:else if st.behind}
                    <span class="warn">on {st.branch} · {st.behind} commit{st.behind === 1 ? '' : 's'} behind</span>
                  {:else}
                    <span class="ok-text">on {st.branch} · up to date{st.dirty ? ` · ${st.dirty} edited` : ''}</span>
                  {/if}
                </div>
              {/each}
              {#each behind.filter((b) => b.new.length) as b (b.name)}
                <div class="aside small"><span class="sub">New in <span class="mono">{shortRepo(b.name)}</span>: {b.new.map((m) => `"${m}"`).join(', ')}</span></div>
              {/each}
            </div>
          {/if}
        </section>
      {/if}

      <div class="cols" class:single={!tester.buildTargets.length && !last}>
        <div class="main">
          {#if openTarget}
            {@const bs = buildState(openTarget)}
            <section class="panel output" aria-label="Build output">
              <div class="panel-head">
                <span class="eyebrow">Output · <span class="mono">{shortRepo(openTarget.repo)}{openTarget.dir ? `/${openTarget.dir}` : ''}</span></span>
                <span class="small {bs.tone}">{bs.text}</span>
                <span class="grow"></span>
                <button class="link small" onclick={() => (openLog = '')}>Hide</button>
              </div>
              <pre class="log selectable" use:scrollEnd={tester.builds[openLog].lines.length}>{tester.builds[openLog].lines.join('\n')}</pre>
            </section>
          {/if}
          <section class="panel checklist" aria-label="Checklist">
            <div class="panel-head">
              <span class="eyebrow">Checklist{checks.length ? ` · ${checked} of ${checks.length}` : ''}</span>
              {#if checks.length}<div class="bar"><div style:transform="scaleX({checked / checks.length})"></div></div>{/if}
              <span class="grow"></span>
              {#if checks.length}<button class="link small" aria-expanded={editing} onclick={() => (editing = !editing)}>{editing ? 'Done' : 'Edit'}</button>{/if}
            </div>
            {#if !checks.length}<p class="small muted">Nothing to check yet. Add what you mean to try, and tick it off as you go.</p>{/if}
            <div class="items">
              {#each sections(checks) as sec, si (si)}
                {#if grouped(checks)}<div class="section">{sec.group || 'Your checks'}</div>{/if}
                {#each sec.items as { c, i } (i)}
                  <label class="check"><input type="checkbox" checked={c.done} onchange={() => toggleCheck(i)} /><span class:done={c.done}>{c.text}</span></label>
                {/each}
              {/each}
            </div>
            {#if editing || !checks.length}{@render addCheckForm()}{/if}
          </section>
          {@render description()}
        </div>
        <div class="side">
          {#if tester.buildTargets.length}
            <details class="panel builds" aria-label="Builds">
              <summary class="eyebrow">Builds · {built} of {tester.buildTargets.length} ready</summary>
              <div class="build-head">
                <span class="small muted grow">npm install, then npm run build</span>
                {#if tester.buildTargets.length > 1}<button class="btn small" disabled={anyBuilding} onclick={() => buildEach(id, tester.buildTargets)}>Build all</button>{/if}
              </div>
              {#each tester.buildTargets as t (buildKey(t))}
                {@const b = tester.builds[buildKey(t)]}
                {@const bs = buildState(t)}
                <div class="build">
                  <span class="stack grow">
                    <span class="mono">{shortRepo(t.repo)}{t.dir ? `/${t.dir}` : ''}</span>
                    <span class="small">
                      <span class={bs.tone}>{bs.text}</span>
                      {#if b?.lines.length}<span class="muted">{' · '}</span><button class="link" aria-expanded={openLog === buildKey(t)} onclick={() => (openLog = openLog === buildKey(t) ? '' : buildKey(t))}>{openLog === buildKey(t) ? 'Hide output' : 'Output'}</button>{/if}
                    </span>
                  </span>
                  {#if b?.running}
                    <!-- A double-click on Build lands on Stop, which takes its place: ignore Stop for a moment. -->
                    <button class="btn small" onclick={() => { if (Date.now() - b.at > 600) stopBuild(t) }}><Icon name="close" size={14} />Stop</button>
                  {:else}
                    <button class="btn small" onclick={() => { openLog = buildKey(t); runBuild(id, t) }}><Icon name="play" size={14} />Build</button>
                  {/if}
                </div>
              {/each}
            </details>
          {/if}
          {@render sinceLast()}
        </div>
      </div>
    {:else}
      <section class="repos" aria-label="Repos">
        <div class="row head eyebrow"><div>Repo</div><div>PR</div><div>On your machine</div></div>
        {#if !plan}
          <div class="row"><span class="muted">Looking for {id} on GitHub and in your clones…</span></div>
        {/if}
        {#each plan?.repos ?? [] as r (r.name)}
          {@const ci = prText(r.pr)}
          {@const m = machine(r)}
          <div class="row" class:warnrow={!r.cloned}>
            <span class="stack"><span class="mono">{r.name}</span>{#if r.branch && r.branch !== id}<span class="mono small muted">{r.branch}</span>{/if}</span>
            <div>{#if r.pr}<button class="link mono" onclick={() => api.openURL(r.pr!.url)}>#{r.pr.number}</button>{' · '}{/if}<span class={ci.tone}>{ci.text}</span></div>
            <span class={m.tone}>{m.text}</span>
          </div>
        {/each}
        {#if dirty.length}
          <label class="aside">
            <input type="checkbox" bind:checked={setAside} />
            <span class="stack">
              <span>Set aside my uncommitted work in {dirty.map((r) => shortRepo(r.name)).join(', ')}</span>
              <span class="small muted">Stashed while you test, and put back when you return to main.</span>
            </span>
          </label>
        {/if}
        {#if uncloneable.length}
          <div class="aside small muted">{uncloneable.length} repo{uncloneable.length === 1 ? '' : 's'} will be skipped: turn on cloning in Settings to include {uncloneable.length === 1 ? 'it' : 'them'}.</div>
        {/if}
      </section>
      <div class="cols" class:single={!last}>
        <div class="main">
          <section class="panel checklist" aria-label="Checklist">
            <div class="panel-head">
              <span class="eyebrow">Checklist{plan?.checklist.length ? ' · from the ticket' : ''}</span>
              {#if draft?.length}<span class="small muted">{draft.length} item{draft.length === 1 ? '' : 's'}</span>{/if}
            </div>
            {#if !plan}
              <p class="small muted">Reading the ticket…</p>
            {:else}
              {#if !draft?.length}<p class="small muted">The ticket has no list to test against. Add the checks you mean to try.</p>{/if}
              <div class="items">
                {#each sections(draft ?? []) as sec, si (si)}
                  {#if grouped(draft ?? [])}
                    <div class="section">
                      <span class="grow">{sec.group || 'Your checks'}</span>
                      <button class="link small" onclick={() => { const drop = new Set(sec.items.map((x) => x.i)); draft = (draft ?? []).filter((_, j) => !drop.has(j)) }}>Remove section</button>
                    </div>
                  {/if}
                  {#each sec.items as { c, i } (i)}
                    <div class="check">
                      <span class="bullet"></span>
                      <span class="grow">{c.text}</span>
                      <button class="icon-btn" aria-label="Remove this check" onclick={() => (draft = (draft ?? []).filter((_, j) => j !== i))}><Icon name="close" size={14} /></button>
                    </div>
                  {/each}
                {/each}
              </div>
              {@render addCheckForm()}
            {/if}
          </section>
          {@render description()}
        </div>
        {#if last}<div class="side">{@render sinceLast()}</div>{/if}
      </div>
    {/if}
  </div>

  {#if session && !switching}
    <section class="dock" class:dropping aria-label="Your verdict"
             ondragover={(e) => { e.preventDefault(); dropping = true }}
             ondragleave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) dropping = false }}
             ondrop={(e) => { e.preventDefault(); dropping = false; addFiles(e.dataTransfer?.files) }}>
      {#if recorded}
        {#if problems.length}
          <div class="dock-row">
            <Icon name="alert" color="var(--warn)" />
            <span class="grow small warn selectable">The ticket moved, but {problems.join('; ')}. Add {problems.length === 1 ? 'it' : 'them'} in Jira before going back.</span>
          </div>
        {/if}
        <div class="dock-row" in:fly={enter()}>
          <span class="eyebrow">Verdict</span>
          <span class="pop" in:scale={pop(80)}><Icon name="check" color="var(--ok)" /></span>
          <span class="grow">{recorded}.</span>
          <button class="btn primary" disabled={!!tester.finishing || recordingHere} onclick={() => backToMain(recorded)}>
            {#if session?.repos.length}<Icon name="refresh" spin={tester.finishing === id} />Back to main{:else}<Icon name="close" spin={tester.finishing === id} />Stop testing{/if}
          </button>
        </div>
      {:else if !ticketed}
        <div class="dock-row">
          <span class="eyebrow">Verdict</span>
          <span class="small muted">This change has no Jira ticket: tell {plan?.share?.from ? `@${plan.share.from}` : 'the developer'} how it went, then go back to main.</span>
        </div>
      {:else if verdictsError}
        <div class="dock-row">
          <span class="eyebrow">Verdict</span>
          <span class="small warn">Couldn't read the ticket's workflow: {verdictsError}</span>
          <button class="btn small" onclick={reloadVerdicts}>Try again</button>
          <span class="small muted">Or record the result in Jira, then go back to main.</span>
        </div>
      {:else if !verdicts}
        <div class="dock-row"><span class="eyebrow">Verdict</span><span class="small muted">Reading {id}'s workflow…</span></div>
      {:else if verdicts.length === 0}
        <div class="dock-row"><span class="eyebrow">Verdict</span><span class="small muted">{id} has no moves from its current status. Record the result in Jira, then go back to main.</span></div>
      {:else}
        <div class="dock-row">
          <span class="eyebrow">Verdict</span>
          <div class="choices" role="group" aria-label="How did {id} go? Each choice is a move in its Jira workflow.">
            {#each moreMoves || !mainVerdicts.length ? verdicts : mainVerdicts as v (v.id)}
              <button class="btn choice {v.outcome}" class:on={choice?.id === v.id} aria-pressed={choice?.id === v.id} disabled={recordingHere} onclick={() => pick(v)}>
                <Icon name={v.outcome === 'passed' ? 'check' : v.outcome === 'failed' ? 'x' : 'send'} size={14} />{v.name} → {v.to}
              </button>
            {/each}
            {#if mainVerdicts.length && otherVerdicts.length && !moreMoves}
              <button class="link small" onclick={() => (moreMoves = true)}>More moves ({otherVerdicts.length})</button>
            {/if}
          </div>
        </div>
        <div class="dock-row top">
          <label class="visually-hidden" for="t-note">{noteLabel}</label>
          <textarea id="t-note"
                    bind:this={noteEl}
                    class="input note-input"
                    rows={2}
                    bind:value={note}
                    onpaste={onPaste}
                    placeholder={choice?.outcome === 'failed' ? 'Steps to reproduce, what you expected, what happened' : choice?.outcome === 'passed' ? 'Browsers, pages or cases you covered' : 'What did you see?'}></textarea>
          <label class="btn small pick">
            <input type="file" accept="image/*,video/*,.log,.txt,.har" multiple onchange={(e) => { addFiles(e.currentTarget.files); e.currentTarget.value = '' }} />
            Attach files{files.length ? ` (${files.length})` : ''}
          </label>
        </div>
        {#if files.length}
          <div class="dock-row files appear">
            {#each files as file, i (i)}
              <div class="file">
                {#if file.image}<img src={file.url} alt="" />{:else}<Icon name="code" />{/if}
                <span class="mono small">{file.name}</span>
                <button class="icon-btn" aria-label="Remove {file.name}" onclick={() => (files = files.filter((_, j) => j !== i))}><Icon name="close" size={14} /></button>
              </div>
            {/each}
          </div>
        {/if}
        <div class="dock-row">
          {#if checks.length}
            <label class="then"><input type="checkbox" bind:checked={withChecks} />Add the checklist to the comment</label>
          {/if}
          <label class="then"><input type="checkbox" bind:checked={thenBack} />Then put every repo back on main</label>
          <span class="send">
          <span class="small muted">{!choice ? 'Pick how it went.' : reading ? 'Reading attachments…' : choice.outcome === 'failed' && !note.trim() ? 'Add what went wrong so the developer can fix it.' : commenting ? 'Your note goes on the ticket as a comment.' : 'Nothing is added to the ticket but the move.'}</span>
          <button class="btn record {choice?.outcome ?? ''}" disabled={!canRecord || recordingHere || !!tester.finishing} onclick={record}>
            <Icon name={recordingHere || tester.finishing === id || reading ? 'running' : choice?.outcome === 'failed' ? 'x' : 'check'} spin={recordingHere || tester.finishing === id || reading > 0} />
            {choice ? `Move ${id} to ${choice.to}` : `Move ${id}`}
          </button>
          </span>
        </div>
        <span class="small muted hint">Paste screenshots into the note, or drop files here.</span>
      {/if}
    </section>
  {/if}
</div>

{#snippet addCheckForm()}
  <form class="add" onsubmit={(e) => { e.preventDefault(); addCheck() }}>
    <input class="input" bind:value={newCheck} placeholder="Add a check" aria-label="Add a check" />
    <button class="btn small" disabled={!newCheck.trim()}>Add</button>
  </form>
{/snippet}

{#snippet sinceLast()}
  {#if last}
    <details class="panel" open={last.result === 'failed' && !!last.note}>
      <summary class="eyebrow">Since your last test · {newCommits} commit{newCommits === 1 ? '' : 's'}</summary>
      {#if last.result === 'failed' && last.note}
        <div class="last-note selectable">You failed it {ago(last.at, now)} ago: “{last.note}”</div>
      {/if}
      {#each plan?.changes ?? [] as c (c.repo)}
        {#if c.error}
          <div class="commit"><span class="mono muted">{shortRepo(c.repo)}</span><span class="warn">{c.error}</span><span></span></div>
        {/if}
        {#each c.commits as m (m.sha)}
          <div class="commit"><span class="mono muted">{shortRepo(c.repo)}</span><span title={m.subject}>{m.subject}</span><span class="mono muted">{ago(m.at, now)}</span></div>
        {/each}
      {/each}
      {#if !newCommits && !(plan?.changes ?? []).some((c) => c.error)}
        <p class="small muted">Nothing new has been pushed since you tested it {ago(last.at, now)} ago.</p>
      {/if}
    </details>
  {/if}
{/snippet}

{#snippet description()}
  <details class="panel about" open={!!plan && !plan.checklist.length}>
    <summary class="eyebrow">Ticket description</summary>
    {#if !plan}
      <p class="small muted">Reading the ticket…</p>
    {:else if plan.ticket.error}
      <p class="small warn">{plan.ticket.error}</p>
    {:else if plan.ticket.description}
      <div class="desc selectable"><Description text={plan.ticket.description} /></div>
    {:else}
      <p class="small muted">The ticket has no description.</p>
    {/if}
    {#if url}<button class="link small" onclick={() => api.openURL(url)}>Open the full ticket in Jira <Icon name="external" size={12} /></button>{/if}
  </details>
{/snippet}

<style>
  .page { height: 100%; display: flex; flex-direction: column; overflow: hidden; }
  .scroll { container-type: inline-size; flex: 1; min-height: 0; overflow-y: scroll; padding: 0 calc(32px - var(--scrollbar)) 24px 32px; display: flex; flex-direction: column; gap: 18px; }
  .scroll > * { flex-shrink: 0; }
  header { padding-top: 28px; display: flex; justify-content: space-between; align-items: flex-end; gap: 24px; }
  .heading { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
  .meta { display: flex; gap: 8px; font-size: 12px; color: var(--muted); align-items: center; flex-wrap: wrap; }
  /* The separator leads each item, so a wrapped line never ends on one. */
  .meta > * { white-space: nowrap; }
  .meta > * + *::before { content: '·'; margin-right: 8px; color: var(--muted); }
  h1 { margin: 0; font-family: var(--display); font-weight: 700; font-size: 30px; line-height: 1.15; }
  .actions { position: relative; display: flex; gap: 8px; flex-shrink: 0; }
  /* Under the button, beside the steps, so confirming moves nothing. */
  .confirm-note { position: absolute; right: 0; top: calc(100% + 10px); white-space: nowrap; }
  .big { min-height: 42px; padding: 0 18px; }
  .small { font-size: 12px; }
  .grow { flex: 1; min-width: 0; }
  .stack { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .sub { color: var(--text-2); }
  .ok, .ok-text { color: var(--ok-text); }
  .warn-text { color: var(--warn-text); }
  .link { display: inline-flex; align-items: center; gap: 4px; border: 0; background: none; padding: 0; color: var(--accent-text); cursor: pointer; }
  .link:hover { color: var(--link-hover); }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }

  .steps { display: flex; align-items: center; gap: 12px; margin: 0; padding: 0; list-style: none; font-size: 13px; color: var(--muted); }
  .steps li { display: flex; align-items: center; gap: 8px; }
  .steps .line { width: 40px; height: 1px; margin-right: 4px; background: var(--line-2); }
  .steps .num { width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; font-size: 12px; border: 1px solid var(--line-2); }
  .steps .done { color: var(--ok-text); }
  .steps .done .num { border-color: var(--ok-border); background: var(--ok-bg); }
  .steps .current { color: var(--text); font-weight: 500; }
  .steps .current .num { border-color: var(--accent); background: var(--accent); color: var(--on-accent); }

  .shared { display: flex; gap: 12px; align-items: baseline; padding: 10px 14px; border-radius: 10px; background: var(--accent-bg); border: 1px solid var(--accent); }
  .shared-from { color: var(--accent-text); flex-shrink: 0; }
  .shared-note { white-space: pre-wrap; font-size: 13.5px; line-height: 1.5; min-width: 0; }
  .note { display: flex; gap: 12px; align-items: center; padding: 10px 12px 10px 14px; border-radius: 10px; background: var(--panel); border: 1px solid var(--line); font-size: 13px; color: var(--text-2); }
  .attention { display: flex; flex-direction: column; gap: 10px; padding: 12px 14px 12px 16px; border-radius: 12px; background: var(--warn-row); border: 1px solid var(--warn-border); }
  .attention .eyebrow { color: var(--warn-text); }
  .att-item { display: flex; gap: 12px; align-items: center; font-size: 13px; color: var(--text-2); }
  .banner {
    display: flex; gap: 12px; align-items: center; padding: 10px 12px 10px 16px; border-radius: 10px;
    background: var(--warn-row); border: 1px solid var(--warn-border); color: var(--warn-text); font-size: 13px;
  }

  .repo-card { border: 1px solid var(--line); border-radius: 12px; background: var(--panel); overflow: hidden; }
  .summary { display: flex; align-items: flex-start; gap: 14px; padding: 10px 12px 10px 16px; font-size: 13.5px; }
  /* Status text grows downwards, so the buttons beside it never move. */
  .summary-info { flex: 1; min-width: 0; min-height: 30px; display: flex; flex-wrap: wrap; align-items: center; align-content: center; gap: 4px 14px; line-height: 1.4; }
  .summary-actions { display: flex; gap: 8px; flex-shrink: 0; }
  .chev { display: inline-flex; transition: transform 160ms var(--ease-out); }
  .chev.open { transform: rotate(180deg); }
  .summary .prs { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--ok); flex-shrink: 0; }
  .dot.bad { background: var(--warn); }
  .dot.unknown { background: var(--muted); }
  .repos { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
  .repos.inset { border: 0; border-top: 1px solid var(--line); border-radius: 0; background: var(--bg); }
  .row { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr) minmax(0, 1.5fr); gap: 14px; padding: 12px 16px; align-items: center; border-top: 1px solid var(--line); font-size: 13px; }
  .row > * { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .row.head { border-top: 0; background: var(--panel); padding: 10px 16px; }
  .row.warnrow { background: var(--warn-row); }
  .aside { display: flex; gap: 10px; align-items: flex-start; padding: 14px 16px; border-top: 1px solid var(--line); background: var(--panel); font-size: 13px; }
  .aside input { width: 16px; height: 16px; margin: 2px 0 0; accent-color: var(--accent); }

  .cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 16px; align-items: start; }
  @container (max-width: 820px) {
    .cols { grid-template-columns: minmax(0, 1fr); }
  }
  .cols.single { grid-template-columns: minmax(0, 1fr); }
  .cols.single > .side { display: none; }
  .main, .side { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
  .panel { display: flex; flex-direction: column; gap: 10px; padding: 14px 16px; background: var(--panel); border: 1px solid var(--line); border-radius: 12px; }
  .panel p { margin: 0; }
  .panel.narrow { max-width: 760px; }
  .panel-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  details.panel summary { cursor: pointer; list-style: none; display: flex; align-items: center; gap: 8px; }
  details.panel summary::-webkit-details-marker { display: none; }
  details.panel summary::before {
    content: ''; width: 5px; height: 5px; margin: 0 1px 0 -1px; flex-shrink: 0;
    border-right: 1.5px solid currentColor; border-bottom: 1.5px solid currentColor;
    transform: rotate(-45deg); transition: transform 160ms var(--ease-out);
  }
  details.panel[open] > summary::before { transform: rotate(45deg); }
  details.panel:not([open]) { gap: 0; }
  .desc { line-height: 1.55; color: var(--text-2); font-size: 13.5px; overflow-wrap: anywhere; }
  /* Block, not flex: WebKit leaves a code block's sideways scrollbar out of a flex item's height, so it covers the link below. */
  details.about { display: block; }
  details.about > * + * { margin-top: 10px; }

  .progress { max-width: 760px; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
  .progress-head { display: flex; justify-content: space-between; align-items: center; padding: 12px 16px; background: var(--panel); }
  .bar { width: 220px; height: 6px; border-radius: 3px; background: var(--line); overflow: hidden; }
  .bar > div { height: 100%; background: var(--ok); transform-origin: left; transition: transform 300ms var(--ease-out); }
  .panel .bar { width: 120px; }
  .bar.bad > div { background: var(--warn); }
  .step { display: grid; grid-template-columns: 18px minmax(0, 1fr) auto; gap: 12px; align-items: center; padding: 14px 16px; border-top: 1px solid var(--line); font-size: 13px; }
  .row-actions { display: flex; gap: 8px; }
  .banner.stuck { align-items: flex-start; }
  .banner.stuck > :global(svg) { margin-top: 7px; }
  .stuck-row { display: flex; gap: 12px; align-items: center; }
  .stuck-list { display: flex; flex-direction: column; gap: 6px; }

  .items { display: flex; flex-direction: column; }
  .check { display: flex; gap: 12px; align-items: flex-start; padding: 9px 2px; border-top: 1px solid var(--line); font-size: 13.5px; line-height: 1.45; color: var(--text-2); }
  .items > .check:first-child, .section + .check { border-top: 0; }
  label.check { cursor: pointer; }
  .check input { width: 16px; height: 16px; margin: 2px 0 0; accent-color: var(--accent); flex-shrink: 0; }
  .check .done { color: var(--muted); text-decoration: line-through; }
  .check .bullet { width: 6px; height: 6px; margin: 8px 4px 0; border-radius: 3px; background: var(--muted); flex-shrink: 0; }
  .check .icon-btn { width: 22px; height: 22px; margin-top: -1px; }
  .section { display: flex; align-items: baseline; gap: 12px; margin: 10px 0 2px; font-size: 13px; font-weight: 600; color: var(--text); }
  .section:first-child { margin-top: 0; }
  .add { display: flex; gap: 8px; }
  .add .input { flex: 1; min-height: 30px; font-size: 13px; }
  .builds { gap: 0; }
  .builds[open] > summary { margin-bottom: 10px; }
  .build-head { display: flex; align-items: center; gap: 12px; padding-bottom: 10px; }
  .build { display: flex; gap: 12px; align-items: center; padding: 10px 0; border-top: 1px solid var(--line); font-size: 13px; }
  .build:last-child { padding-bottom: 0; }
  .output .panel-head { justify-content: flex-start; }
  .log { margin: 0; padding: 10px 12px; background: var(--log-bg); border: 1px solid var(--line); border-radius: 8px; font: 12px/1.6 var(--mono); color: var(--text-2); white-space: pre-wrap; word-break: break-word; max-height: 320px; overflow: auto; }
  .commit { display: grid; grid-template-columns: 90px minmax(0, 1fr) auto; gap: 10px; font-size: 13px; }
  .commit > * { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .last-note { padding: 10px 12px; border-radius: 8px; background: var(--warn-bg); border: 1px solid var(--warn-border); color: var(--warn-text); font-size: 13px; line-height: 1.45; }

  .dock { flex-shrink: 0; display: flex; flex-direction: column; gap: 10px; padding: 12px 32px; border-top: 1px solid var(--line); background: var(--panel); }
  .dock.dropping { background: var(--accent-bg); }
  .dock-row { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 12px; font-size: 13px; }
  .dock-row.top { align-items: flex-start; }
  .note-input { flex: 1; min-width: 220px; min-height: 30px; padding: 6px 12px; font-size: 13px; resize: vertical; }
  .choices { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .choice.passed { color: var(--ok-text); }
  .choice.failed { color: var(--warn-text); }
  .choice.passed :global(svg) { color: var(--ok); }
  .choice.failed :global(svg) { color: var(--warn); }
  .choice.on.passed { border-color: var(--ok-border); background: var(--ok-bg); color: var(--ok-text); }
  .choice.on.failed { border-color: var(--warn-border); background: var(--warn-bg); color: var(--warn-text); }
  .choice.on.moved { border-color: var(--accent); background: var(--accent-bg); }
  .then { display: flex; gap: 8px; align-items: center; cursor: pointer; }
  .then input { width: 16px; height: 16px; margin: 0; accent-color: var(--accent); }
  .send { margin-left: auto; display: flex; align-items: center; gap: 12px; text-align: right; }
  .record { white-space: normal; text-align: center; }
  .record.passed { border-color: var(--ok-border); background: var(--ok-bg); color: var(--ok-text); }
  .record.failed { border-color: var(--warn-border); background: var(--warn-bg); color: var(--warn-text); }
  .record.moved { border-color: var(--accent); background: var(--accent); color: var(--on-accent); }
  .hint { margin-top: -4px; }
  .files { gap: 8px 16px; }
  .file { display: flex; gap: 8px; align-items: center; }
  .file img { width: 44px; height: 32px; object-fit: cover; border-radius: 4px; background: var(--line); }
  .pick { position: relative; }
  .pick input { position: absolute; width: 1px; height: 1px; opacity: 0; }
  .pick:focus-within { outline: 2px solid var(--accent); outline-offset: 2px; }

  .appear { transition: opacity 150ms var(--ease-out), transform 150ms var(--ease-out); }
  @starting-style {
    .appear { opacity: 0; transform: translateY(4px); }
  }

  @media (prefers-reduced-motion: reduce) {
    .bar > div, .chev, details.panel summary::before { transition: none; }
    .appear { transition: opacity 150ms var(--ease-out); }
    @starting-style {
      .appear { transform: none; }
    }
  }
  /* Neo-brutal: thick outlines, and a hard shadow on blocks that stand on the page. */
  :global(html[data-theme='brutal']) .attention { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .banner { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .shared { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .note { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .repo-card { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .repos:not(.inset) { border: 2px solid var(--line); box-shadow: 4px 4px 0 var(--line); }
  :global(html[data-theme='brutal']) .repos.inset { border-top: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .log { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .choices .choice.on.on { transform: translate(3px, 3px); box-shadow: none; }
  :global(html[data-theme='brutal']) .builds .btn { box-shadow: 2px 2px 0 var(--line); }
  :global(html[data-theme='brutal']) .builds .btn:hover:not(:disabled) { box-shadow: 3px 3px 0 var(--line); }
  :global(html[data-theme='brutal']) .build { border-top: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .last-note { border: 2px solid var(--line); }
  :global(html[data-theme='brutal']) .steps { color: var(--line); font-weight: 600; }
  :global(html[data-theme='brutal']) .steps .num {
    width: 24px; height: 24px; border: 2px solid var(--line); border-radius: 6px; background: var(--panel);
    font-family: var(--mono); font-weight: 700; color: var(--line);
  }
  :global(html[data-theme='brutal']) .steps .done { color: var(--line); }
  :global(html[data-theme='brutal']) .steps .done .num { border-color: var(--line); background: var(--ok-bg); }
  :global(html[data-theme='brutal']) .steps .current { font-weight: 800; }
  :global(html[data-theme='brutal']) .steps .current .num { border-color: var(--line); background: var(--selected); color: var(--line); box-shadow: 2px 2px 0 var(--line); }
  :global(html[data-theme='brutal']) .steps .line { height: 0; background: none; border-top: 2px dashed var(--line); }
  :global(html[data-theme='brutal']) .steps :is(.done, .current) .line { border-top-style: solid; }
</style>
