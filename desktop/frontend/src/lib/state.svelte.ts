import { api, errorText, on } from './api'
import { BusyError, queuedSummary } from './busy'
import { prefs, saveSettings } from './settings.svelte'
import { group, landed } from './stacks'
import type { Activity, ChangeSummary, ChangeView, CheckEvent, CleanItem, Inbox, Route, TrainEvent, TrainRun } from './types'

export const app = $state({
  route: { name: 'inbox' } as Route,
  changes: [] as ChangeSummary[],
  views: {} as Record<string, ChangeView>,
  inbox: null as Inbox | null,
  inboxLoading: false,
  checks: {} as Record<string, CheckEvent[]>,
  activity: {} as Record<string, Activity[]>,
  composer: false,
  trainOpen: false,
  palette: false,
  trains: {} as Record<string, TrainRun>,
  cleanPlan: null as CleanItem[] | null,
  cleanLoading: false,
  error: '',
  // retry is the refused action behind the shown error, run once its change frees.
  retry: null as BusyError | null,
  // busy is what holds each change, and queued its actions waiting to run.
  busy: {} as Record<string, string>,
  queued: {} as Record<string, number>,
  // notice is a passing outcome toast, such as a queued action finishing.
  notice: null as { text: string; ok: boolean } | null,
})

// activeEntries are the changes still in flight, a stack as one entry, in the
// user's order: the sidebar's draggable list and the ⌘1–⌘9 jumps.
export function activeEntries() {
  return group(app.changes).filter((e) => !landed(e))
}

export function currentId(): string {
  return app.route.name === 'change' ? app.route.id : ''
}

const viewSeq: Record<string, number> = {}

export function navigate(route: Route) {
  app.route = route
  app.composer = false
  app.trainOpen = false
  const id = currentId()
  api.focus(id)
  if (id) {
    const seq = (viewSeq[id] ?? 0) + 1
    viewSeq[id] = seq
    // A pushed "change" event bumps viewSeq, so it wins over this older read.
    api.change(id).then((v) => { if (viewSeq[id] === seq) app.views[id] = v }).catch(fail)
  }
  if (route.name === 'inbox') {
    loadInbox(false)
    if (Date.now() - cleanAt > cleanStale) loadCleanPlan()
  }
}

// Change ids with a switch in flight, so every button for them shows it.
export const switching = $state<Record<string, boolean>>({})

// The leg ('*' for all) whose checks are running, per change id, kept across view switches.
export const checkingLegs = $state<Record<string, string | null>>({})

// checkOut puts every repo of a branch-based change onto its branch (toBase:
// back onto each repo's base), logging each repo's outcome.
export async function checkOut(id: string, toBase = false) {
  switching[id] = true
  try {
    const results = await api.switchTo(id, toBase)
    for (const r of results) log(id, `${r.leg}: ${r.message}`, r.ok ? 'muted' : 'warn')
    const stuck = results.filter((r) => !r.ok)
    if (stuck.length) fail(`${stuck.map((r) => r.leg).join(', ')} stayed put: ${stuck[0].message.replace(/^stayed put: /, '')}`)
    await api.focus(currentId())
  } catch (e) {
    fail(e)
  } finally {
    switching[id] = false
  }
}

// Sequence numbers drop a slow reply that lands after a newer read or pushed event.
let cleanSeq = 0
let changesSeq = 0
let inboxSeq = 0

// cleanAt is when the clean plan was last read: it takes git and GitHub calls
// for every change, so opening the inbox again soon after reuses it.
let cleanAt = 0
const cleanStale = 60_000

export function loadCleanPlan() {
  const n = ++cleanSeq
  app.cleanLoading = true
  cleanAt = Date.now()
  api.cleanPlan()
    .then((p) => { if (n === cleanSeq) app.cleanPlan = p })
    .catch((e) => {
      if (n === cleanSeq) cleanAt = 0
      fail(e)
    })
    .finally(() => { if (n === cleanSeq) app.cleanLoading = false })
}

function recordTrain(ev: TrainEvent) {
  const run = app.trains[ev.change] ?? { running: true, events: [], error: '' }
  run.events = [...run.events, ev]
  app.trains[ev.change] = run
  const where = ev.leg ? `${ev.leg}: ` : ''
  log(ev.change, `Train · ${where}${ev.phase} ${ev.detail}`.trim(), ev.phase === 'merged' || ev.phase === 'done' ? 'ok' : 'muted')
}

// loadChanges rereads the change list, which picks up changes td made while the app was open.
export function loadChanges() {
  const n = ++changesSeq
  api.changes().then((c) => { if (n === changesSeq) app.changes = c }).catch(fail)
}

// loadInbox with force follows a refresh or a switch to other changes, so the
// clean plan is read again too when the inbox next opens.
export function loadInbox(force: boolean) {
  loadChanges()
  if (force) cleanAt = 0
  const n = ++inboxSeq
  app.inboxLoading = true
  api.inbox(force)
    .then((i) => { if (n === inboxSeq) app.inbox = i })
    .catch(fail)
    .finally(() => { if (n === inboxSeq) app.inboxLoading = false })
}

// log adds to a change's activity and its saved history; entries the backend
// sends were saved there already.
export function log(id: string, text: string, tone: Activity['tone'] = 'muted', saved = false) {
  const list = app.activity[id] ?? []
  app.activity[id] = [{ at: Date.now(), text, tone }, ...list].slice(0, 300)
  if (!saved) api.record(id, text, tone)
}

export async function loadHistory(id: string) {
  const saved = (await api.history(id)).map((e) => ({ at: Date.parse(e.at), text: e.text, tone: e.tone }))
  // Entries logged just before may not be saved yet, so they're kept.
  const pending = (app.activity[id] ?? []).filter((a) => !saved.some((e) => e.text === a.text))
  app.activity[id] = [...pending, ...saved].sort((a, b) => b.at - a.at).slice(0, 300)
}

export function fail(e: unknown) {
  app.error = errorText(e)
  app.retry = e instanceof BusyError ? e : null
}

let noticeTimer: ReturnType<typeof setTimeout> | undefined

export function notice(n: { text: string; ok: boolean }) {
  app.notice = n
  clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => (app.notice = null), 8000)
}

export async function runWhenFree() {
  const r = app.retry
  if (!r) return
  app.error = ''
  app.retry = null
  app.queued[r.change] = (app.queued[r.change] ?? 0) + 1
  const after = app.busy[r.change] || 'the other action'
  try {
    await api.waitFree(r.change)
    const outcome = queuedSummary(r.action, after, await r.retry())
    notice(outcome)
    api.notifyQueued(r.change, outcome.text).catch(() => {})
  } catch (e) {
    fail(e)
  } finally {
    app.queued[r.change]--
  }
}

// openLink opens a clicked link in the browser instead of the app's webview.
export function openLink(e: MouseEvent) {
  const a = (e.target as HTMLElement).closest('a')
  if (!a) return
  e.preventDefault()
  api.openURL(a.href).catch(fail)
}

// A check's events replace its earlier entry, so the panel shows one row per
// check that moves from running to its result.
function recordCheck(ev: CheckEvent) {
  const list = app.checks[ev.change] ?? []
  const i = list.findIndex((c) => c.leg === ev.leg && c.name === ev.name)
  if (i >= 0) list[i] = ev
  else list.push(ev)
  app.checks[ev.change] = list
}

// openShared opens a developer's tester link on its tester page, switching
// to tester mode for it.
export async function openShared(text: string) {
  try {
    const { key } = await api.openShare(text)
    if (prefs.settings.mode !== 'tester') await saveSettings({ mode: 'tester' })
    navigate({ name: 'test', id: key })
  } catch (e) {
    fail(e)
  }
}

// takeLink opens the link macOS started or woke the app with, if any.
export async function takeLink() {
  const link = await api.takeShareLink()
  if (link) openShared(link)
}

export function init() {
  loadInbox(false)
  window.addEventListener('focus', loadChanges)
  on<ChangeView>('change', (v) => {
    viewSeq[v.id] = (viewSeq[v.id] ?? 0) + 1
    app.views[v.id] = v
  })
  on<ChangeSummary[]>('changes', (c) => { changesSeq++; app.changes = c })
  on<Inbox>('inbox', (i) => { inboxSeq++; app.inbox = i; app.inboxLoading = false })
  on<CheckEvent>('check', recordCheck)
  on<TrainEvent>('train', recordTrain)
  on<{ change: string; text: string; tone: Activity['tone'] }>('activity', (a) => log(a.change, a.text, a.tone, true))
  on<string>('error', (e) => { app.error = e; app.retry = null })
  on<{ change: string; what: string }>('busy', (b) => { app.busy[b.change] = b.what })
  api.busy().then((list) => { for (const b of list ?? []) app.busy[b.change] = b.what }).catch(fail)
  on('share-link', takeLink)
  on<string>('open', (id) => {
    // Notifications are sent in either mode; tester mode has no change pages.
    if (prefs.settings.mode === 'tester') navigate({ name: 'ready' })
    else navigate(id ? { name: 'change', id } : { name: 'inbox' })
  })
  window.addEventListener('focus', () => {
    api.windowActive(true)
    api.focus(currentId())
  })
  window.addEventListener('blur', () => api.windowActive(false))
  api.windowActive(document.hasFocus())
}
