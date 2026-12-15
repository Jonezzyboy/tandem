import { api, on } from './api'
import { fail } from './state.svelte'
import { plainLine, shortRepo } from './format'
import type { BuildEvent, BuildTarget, QueueItem, TestCheck, TestFinish, TesterQueue, TesterState, TestRecord, TestRepoStatus, TestStep, VerdictResult } from './types'

export const tester = $state({
  queue: null as TesterQueue | null,
  queueLoading: false,
  state: { sessions: [], history: [] } as TesterState,
  // The status of statusKey's repos under test.
  status: [] as TestRepoStatus[],
  statusKey: '',
  statusLoading: false,
  // The change whose repos are being switched, and each repo's progress.
  starting: '',
  steps: {} as Record<string, TestStep>,
  pulling: false,
  // The change whose repos are going back to main.
  finishing: '',
  // The change whose verdict is being recorded; its uploads can take minutes.
  recording: '',
  // The last finished test, shown on the home page until dismissed: the
  // verdict recorded, if any, and how each repo went back.
  finished: null as { key: string; verdict: string; outcome: TestFinish } | null,
  // The packages in the repos under test that can be built, and each one's
  // latest build, by buildKey.
  buildTargets: [] as BuildTarget[],
  builds: {} as Record<string, Build>,
  // When each repo under test last moved, so builds from before look stale.
  movedAt: {} as Record<string, number>,
  // What the last pull did, such as "updated app-charge", and for which change.
  pullNote: { key: '', text: '' },
  // Kept here so the queue's filters survive leaving the page and coming back.
  filters: { view: 'all' as QueueView, text: '', status: '', repo: '', assignee: '', sort: 'waiting' as QueueSort },
})

export interface Build {
  running: boolean
  ok: boolean
  error: string
  lines: string[]
  at: number
}

const BUILD_LINES = 400

export const buildKey = (t: { repo: string; dir: string }) => `${t.repo}\u0000${t.dir}`

// session is the change keyed key under test, if it is.
export const session = (key: string) => tester.state.sessions.find((s) => s.key === key) ?? null

// loadBuilds returns key's build targets, and shows them if key is still open.
export async function loadBuilds(key: string): Promise<BuildTarget[]> {
  let targets: BuildTarget[] = []
  if (session(key)) {
    try {
      targets = await api.testerBuilds(key)
    } catch (e) {
      fail(e)
      return []
    }
  }
  if (tester.statusKey === key) tester.buildTargets = targets
  return targets
}

export async function runBuild(key: string, t: BuildTarget) {
  tester.builds[buildKey(t)] = { running: true, ok: false, error: '', lines: [], at: Date.now() }
  try {
    await api.testerBuild(key, t.repo, t.dir)
  } catch (e) {
    tester.builds[buildKey(t)] = { running: false, ok: false, error: String(e), lines: [], at: Date.now() }
  }
}

// buildMoved starts the builds in repos whose checkout just changed, so the
// packages under test match the code.
async function buildMoved(key: string, repos: string[]) {
  if (!repos.length) return
  const targets = await loadBuilds(key)
  await buildEach(key, targets.filter((t) => repos.includes(t.repo)))
}

// buildEach starts the builds of targets that aren't running, in the backend's
// order: each is registered before the next starts, so a package depending on
// an earlier one waits for its build.
export async function buildEach(key: string, targets: BuildTarget[]) {
  for (const t of targets) if (!tester.builds[buildKey(t)]?.running) await runBuild(key, t)
}

export function stopBuild(t: BuildTarget) {
  api.testerBuildStop(t.repo, t.dir)
}

export type QueueView = 'all' | 'ready' | 'retests'
export type QueueSort = 'waiting' | 'updated' | 'priority'

// lastTest is the newest test of key on this machine.
export function lastTest(key: string): TestRecord | undefined {
  return tester.state.history.find((r) => r.key === key)
}

// A ticket is a retest when it was last failed here and is back to test again.
export function isRetest(key: string): boolean {
  return lastTest(key)?.result === 'failed'
}

export type QueueCI = 'passing' | 'failing' | 'running' | 'none' | 'loading'

export function queueCI(item: QueueItem): QueueCI {
  if (!item.prsLoaded) return 'loading'
  if (item.prs.length === 0) return 'none'
  if (item.prs.some((p) => p.fail > 0)) return 'failing'
  if (item.prs.some((p) => p.pending > 0)) return 'running'
  return 'passing'
}

// queueSeq drops a slow reply that lands after a newer read or pushed queue.
let queueSeq = 0

export async function loadQueue(force = false) {
  const n = ++queueSeq
  tester.queueLoading = true
  try {
    const q = await api.testerQueue(force)
    if (n === queueSeq) tester.queue = q
  } catch (e) {
    fail(e)
  } finally {
    if (n === queueSeq) tester.queueLoading = false
  }
}

export async function loadState() {
  try {
    tester.state = await api.testerState()
  } catch (e) {
    fail(e)
  }
}

export async function loadStatus(key: string) {
  if (tester.statusKey !== key) Object.assign(tester, { status: [], buildTargets: [] })
  tester.statusKey = key
  if (!session(key)) {
    tester.status = []
    return
  }
  tester.statusLoading = true
  try {
    const status = await api.testerStatus(key)
    if (tester.statusKey === key) tester.status = status
  } catch (e) {
    fail(e)
  } finally {
    if (tester.statusKey === key) tester.statusLoading = false
  }
}

export async function startTest(key: string, title: string, url: string, repos: { name: string; branch: string }[], setAside: boolean, checks: TestCheck[]): Promise<TestStep[]> {
  tester.starting = key
  tester.pullNote = { key: '', text: '' }
  tester.steps = Object.fromEntries(repos.map((r) => [r.name, { repo: r.name, done: false, ok: false, message: 'waiting…', sha: '' }]))
  try {
    const steps = await api.testerStart({ key, title, url, repos, setAside, checks })
    for (const s of steps) {
      tester.steps[s.repo] = s
      tester.movedAt[s.repo] = Date.now()
    }
    await loadState()
    if (tester.statusKey === key) loadStatus(key)
    buildMoved(key, steps.filter((s) => s.ok).map((s) => s.repo))
    return steps
  } catch (e) {
    fail(e)
    return []
  } finally {
    tester.starting = ''
  }
}

export async function pullLatest(key: string) {
  tester.pulling = true
  try {
    const steps = await api.testerPull(key)
    const moved = steps.filter((s) => s.ok && s.message !== 'up to date')
    for (const s of moved) tester.movedAt[s.repo] = Date.now()
    tester.pullNote = { key, text: moved.length ? `updated ${moved.map((s) => shortRepo(s.repo)).join(', ')}` : steps.every((s) => s.ok) ? 'already up to date' : '' }
    const stuck = steps.filter((s) => !s.ok)
    if (stuck.length) fail(stuck.map((s) => `${shortRepo(s.repo)}: ${s.message}`).join('; '))
    buildMoved(key, moved.map((s) => s.repo))
    if (tester.statusKey === key) await loadStatus(key)
  } catch (e) {
    fail(e)
  } finally {
    tester.pulling = false
  }
}

// Saves run one at a time, each sending the list as it is then: parallel calls
// can land out of order and save an older list last.
let checksSaving: Promise<void> = Promise.resolve()

export function saveChecks(key: string, checks: TestCheck[]): Promise<void> {
  const current = session(key)
  if (!current) return checksSaving
  current.checks = checks
  checksSaving = checksSaving.then(async () => {
    try {
      await api.testerChecks(key, session(key)?.checks ?? checks)
    } catch (e) {
      fail(e)
    }
  })
  return checksSaving
}

// verdict moves the ticket under test along the chosen transition, commenting
// with the note and checklist and attaching files. It returns what happened,
// or null when the ticket didn't move.
export async function verdict(req: { key: string; id: string; note: string; withChecks: boolean; files: { name: string; data: string }[] }): Promise<VerdictResult | null> {
  tester.recording = req.key
  try {
    await checksSaving
    const res = await api.testerVerdict(req)
    await loadState()
    loadQueue(true)
    return res
  } catch (e) {
    fail(e)
    return null
  } finally {
    tester.recording = ''
  }
}

// finish puts key's repos back on main. verdictMsg is what was recorded on the
// ticket, for the summary. It returns whether every repo made it back.
export async function finish(key: string, verdictMsg = ''): Promise<boolean> {
  const current = session(key)
  if (!current) return true
  if (!verdictMsg && current.verdict) verdictMsg = `${current.key} moved to ${current.verdict.to}`
  if (tester.recording === key) {
    fail(`${key}'s result is still being recorded: go back once it finishes`)
    return false
  }
  tester.finishing = key
  try {
    const outcome = await api.testerFinish(key)
    tester.finished = { key: current.key, verdict: verdictMsg, outcome }
    await loadState()
    loadQueue(true)
    if (outcome.done) {
      for (const k of Object.keys(tester.builds)) if (current.repos.some((r) => k.startsWith(`${r.name}\u0000`))) delete tester.builds[k]
      tester.pullNote = { key: '', text: '' }
      if (tester.statusKey === key) Object.assign(tester, { status: [], buildTargets: [] })
    } else if (tester.statusKey === key) loadStatus(key)
    return outcome.done
  } catch (e) {
    fail(e)
    return false
  } finally {
    tester.finishing = ''
  }
}

export function initTester() {
  loadState()
  on<TestStep>('tester-step', (s) => {
    if (tester.starting) tester.steps[s.repo] = s
  })
  on<TesterQueue>('tester-queue', (q) => { queueSeq++; tester.queue = q; tester.queueLoading = false })
  on<BuildEvent>('tester-build', (ev) => {
    const b = (tester.builds[buildKey(ev)] ??= { running: true, ok: false, error: '', lines: [], at: Date.now() })
    if (ev.done) {
      Object.assign(b, { running: false, ok: ev.ok, error: ev.error, at: Date.now() })
      return
    }
    b.lines.push(plainLine(ev.line))
    if (b.lines.length > BUILD_LINES) b.lines.splice(0, b.lines.length - BUILD_LINES)
  })
}
