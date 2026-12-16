import * as App from '@wailsjs/go/main/App'
import { EventsOn } from '@wailsjs/runtime/runtime'
import type {
  BranchInfo, ChangeSummary, ChangeView, CheckEvent, CleanItem, CleanResult, Inbox, JiraAccount, JiraTicket, LegResult, PinItem, PRPreview, PRRequest,
  BuildTarget, LegDiff, LegImpact, TestCheck, TestFinish, TesterPlan, TesterQueue, TesterState, TestRepoStatus, TestStep, VerdictOption, VerdictResult,
  NotifyStatus, PRDraft, Reviewer, Share, ShareLinks, Unpushed, CILog, LegThreads, RaiseRequest, ResolveReason, RepoInfo, RootInfo, SetupItem, StartItem, SyncStep, TrainPlan, Update,
} from './types'
import { retryable } from './busy'

// The generated bindings type results as model classes; the JSON is plain
// objects, so they are re-typed here as the interfaces the UI uses.
const calls = {
  changes: () => App.Changes() as unknown as Promise<ChangeSummary[]>,
  change: (id: string) => App.Change(id) as unknown as Promise<ChangeView>,
  focus: (id: string) => App.Focus(id),
  refresh: (id: string) => App.Refresh(id),
  sync: (id: string) => App.Sync(id) as unknown as Promise<LegResult[]>,
  check: (id: string, leg = '', changedOnly = false) => App.Check(id, leg, changedOnly) as unknown as Promise<CheckEvent[]>,
  draftDescription: (id: string) => App.DraftDescription(id),
  apiImpact: (id: string) => App.APIImpact(id) as unknown as Promise<LegImpact[]>,
  changeDiff: (id: string) => App.ChangeDiff(id) as unknown as Promise<LegDiff[]>,
  syncPlan: (id: string) => App.SyncPlan(id) as unknown as Promise<SyncStep[]>,
  undoSync: (id: string) => App.UndoSync(id) as unknown as Promise<LegResult[]>,
  canUndoSync: (id: string) => App.CanUndoSync(id),
  history: (id: string) => App.History(id) as unknown as Promise<{ at: string; text: string; tone: 'ok' | 'warn' | 'muted' }[]>,
  record: (id: string, text: string, tone: string) => App.Record(id, text, tone),
  reviewers: (id: string) => App.Reviewers(id) as unknown as Promise<Reviewer[]>,
  planPRs: (id: string, req: PRRequest) => App.PlanPRs(id, req as never) as unknown as Promise<PRPreview>,
  publishPRs: (id: string, req: PRRequest) => App.PublishPRs(id, req as never) as unknown as Promise<PRPreview>,
  inbox: (force = false) => App.Inbox(force) as unknown as Promise<Inbox>,
  repos: () => App.Repos() as unknown as Promise<RepoInfo[]>,
  keyBranches: (id: string) => App.KeyBranches(id),
  branchRepos: (branch: string) => App.BranchRepos(branch) as unknown as Promise<BranchInfo[]>,
  start: (id: string, title: string, repos: string[], worktrees = false, ticket = '', parent = '') =>
    App.Start({ id, title, repos, worktrees, ticket, parent } as never) as unknown as Promise<StartItem[]>,
  nextPartName: (id: string) => App.NextPartName(id),
  link: (id: string, up: string, down: string) => App.Link(id, up, down),
  rename: (id: string, title: string) => App.Rename(id, title),
  renameStack: (id: string, title: string) => App.RenameStack(id, title),
  reorder: (ids: string[]) => App.Reorder(ids),
  setBranch: (id: string, branch: string) => App.SetBranch(id, branch),
  setLegBranch: (id: string, leg: string, branch: string) => App.SetLegBranch(id, leg, branch),
  setTicket: (id: string, link: string) => App.SetTicket(id, link),
  jiraLookup: (link: string) => App.JiraLookup(link) as unknown as Promise<JiraTicket>,
  guessTicket: (branch: string) => App.GuessTicket(branch) as unknown as Promise<JiraTicket>,
  jiraAccount: () => App.JiraAccount() as unknown as Promise<JiraAccount>,
  saveJira: (email: string, token: string) => App.SaveJira(email, token) as unknown as Promise<JiraAccount>,
  testerQueue: (force = false) => App.TesterQueue(force) as unknown as Promise<TesterQueue>,
  testerPlan: (key: string) => App.TesterPlan(key) as unknown as Promise<TesterPlan>,
  testerState: () => App.TesterState() as unknown as Promise<TesterState>,
  testerStart: (req: { key: string; title: string; url: string; repos: { name: string; branch: string }[]; setAside: boolean; checks: TestCheck[] }) =>
    App.TesterStart(req as never) as unknown as Promise<TestStep[]>,
  testerChecks: (key: string, checks: TestCheck[]) => App.TesterChecks(key, checks as never),
  testerBuilds: (key: string) => App.TesterBuilds(key) as unknown as Promise<BuildTarget[]>,
  testerBuild: (key: string, repo: string, dir: string) => App.TesterBuild(key, repo, dir),
  testerBuildStop: (repo: string, dir: string) => App.TesterBuildStop(repo, dir),
  testerStatus: (key: string) => App.TesterStatus(key) as unknown as Promise<TestRepoStatus[]>,
  testerPull: (key: string) => App.TesterPull(key) as unknown as Promise<TestStep[]>,
  testerFinish: (key: string) => App.TesterFinish(key) as unknown as Promise<TestFinish>,
  testerVerdicts: (key: string) => App.TesterVerdicts(key) as unknown as Promise<VerdictOption[]>,
  testerVerdict: (req: { key: string; id: string; note: string; withChecks: boolean; files: { name: string; data: string }[] }) =>
    App.TesterVerdict(req as never) as unknown as Promise<VerdictResult>,
  testerForget: (key: string, repo: string) => App.TesterForget(key, repo),
  jiraStatuses: () => App.JiraStatuses() as unknown as Promise<string[]>,
  openURL: (url: string) => App.OpenURL(url),
  openFolder: (path: string) => App.OpenFolder(path),
  openEditor: (path: string) => App.OpenEditor(path),
  addRepos: (id: string, repos: string[], branches: Record<string, string> = {}) => App.AddRepos(id, repos, branches) as unknown as Promise<StartItem[]>,
  repoBranches: (repo: string) => App.RepoBranches(repo) as Promise<string[]>,
  removeLeg: (id: string, leg: string) => App.RemoveLeg(id, leg),
  unlink: (id: string, up: string, down: string) => App.Unlink(id, up, down),
  switchTo: (id: string, toBase = false) => App.Switch(id, toBase) as unknown as Promise<LegResult[]>,
  pin: (id: string) => App.Pin(id) as unknown as Promise<PinItem[]>,
  commitPins: (id: string) => App.CommitPins(id) as unknown as Promise<LegResult[]>,
  trainPlan: (id: string) => App.TrainPlan(id) as unknown as Promise<TrainPlan>,
  startTrain: (id: string, method: string) => App.StartTrain(id, method),
  cancelTrain: (id: string) => App.CancelTrain(id),
  cleanPlan: () => App.CleanPlan() as unknown as Promise<CleanItem[]>,
  clean: (ids: string[]) => App.Clean(ids) as unknown as Promise<CleanResult[]>,
  discardPlan: (id: string) => App.DiscardPlan(id) as unknown as Promise<CleanItem>,
  discard: (id: string) => App.Discard(id) as unknown as Promise<CleanResult>,
  setup: () => App.Setup() as unknown as Promise<SetupItem[]>,
  runSetupFix: (id: string) => App.RunSetupFix(id),
  codeRoots: () => App.CodeRoots() as unknown as Promise<RootInfo[]>,
  notificationStatus: () => App.NotificationStatus() as unknown as Promise<NotifyStatus>,
  allowNotifications: () => App.AllowNotifications() as unknown as Promise<NotifyStatus>,
  testNotification: () => App.TestNotification(),
  openNotificationSettings: () => App.OpenNotificationSettings(),
  windowActive: (active: boolean) => App.WindowActive(active),
  draft: (id: string) => App.Draft(id) as unknown as Promise<PRDraft | null>,
  saveDraft: (id: string, d: PRDraft) => App.SaveDraft(id, d as never),
  discardDraft: (id: string) => App.DiscardDraft(id),
  rerunFailed: (id: string, leg: string) => App.RerunFailed(id, leg),
  failedLog: (id: string, leg: string, url: string) => App.FailedLog(id, leg, url) as unknown as Promise<CILog>,
  shareCheck: (id: string) => App.ShareCheck(id) as unknown as Promise<Unpushed[] | null>,
  pushLeg: (id: string, leg: string) => App.PushLeg(id, leg),
  reviewThreads: (id: string) => App.ReviewThreads(id) as unknown as Promise<LegThreads[]>,
  replyThread: (id: string, leg: string, thread: string, reply: string, reason: ResolveReason | '') => App.ReplyThread(id, leg, thread, reply, reason),
  raiseThread: (id: string, leg: string, r: RaiseRequest) => App.RaiseThread(id, leg, r as never),
  shareLink: (id: string, note: string) => App.ShareLink(id, note) as unknown as Promise<ShareLinks>,
  openShare: (text: string) => App.OpenShare(text) as unknown as Promise<{ key: string; share: Share }>,
  takeShareLink: () => App.TakeShareLink(),
  waitFree: (id: string) => App.WaitFree(id),
  busy: () => App.Busy() as unknown as Promise<{ change: string; what: string }[]>,
  notifyQueued: (id: string, body: string) => App.NotifyQueued(id, body),
}

export const api = retryable(calls)

export function on<T>(event: string, fn: (data: T) => void): () => void {
  return EventsOn(event, fn as (...data: unknown[]) => void)
}

export function errorText(e: unknown): string {
  return typeof e === 'string' ? e : e instanceof Error ? e.message : String(e)
}
