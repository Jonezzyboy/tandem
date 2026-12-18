// Keep in sync with busyError in desktop/app.go.
const busyPrefix = 'Tandem is busy with '

// BusyError is an action refused while its change was held, with the call to
// run again once the change frees.
export class BusyError extends Error {
  change: string
  action: string
  retry: () => Promise<unknown>

  constructor(message: string, change: string, action: string, retry: () => Promise<unknown>) {
    super(message)
    this.change = change
    this.action = action
    this.retry = retry
  }
}

function changeOf(arg: unknown): string {
  return typeof arg === 'string' ? arg : ((arg as { id?: string } | null)?.id ?? '')
}

export function errorText(e: unknown): string {
  return typeof e === 'string' ? e : e instanceof Error ? e.message : String(e)
}

export function retryable<T extends object>(fns: T): T {
  return Object.fromEntries(Object.entries(fns).map(([name, fn]) => [name, (...args: unknown[]) => {
    const call = () => fn(...args)
    const out = call()
    if (!(out instanceof Promise)) return out
    return out.catch((e: unknown) => {
      const text = errorText(e)
      const change = changeOf(args[0])
      throw text.startsWith(busyPrefix) && change ? new BusyError(text, change, name, call) : e
    })
  }])) as T
}

const labels: Record<string, string> = {
  switchTo: 'Switching branches', sync: 'Sync', undoSync: 'Undoing the sync', publishPRs: 'Publishing PRs',
  pin: 'Pinning Go modules', commitPins: 'Commit & push', check: 'Checks', pushLeg: 'The push',
}

function label(action: string): string {
  if (labels[action]) return labels[action]
  const words = action.replace(/([A-Z])/g, ' $1').toLowerCase()
  return words.charAt(0).toUpperCase() + words.slice(1)
}

// queuedSummary says how an action run from the queue went, naming the first
// repo it failed in when its result is per repo.
export function queuedSummary(action: string, after: string, result: unknown): { text: string; ok: boolean } {
  const head = `${label(action)} ran once ${after} finished`
  const legs = Array.isArray(result) ? (result as { leg?: string; ok?: boolean; message?: string }[]) : []
  const failed = legs.filter((l) => l.ok === false)
  if (!failed.length) return { text: head, ok: true }
  const first = failed[0]
  return { text: `${head}, but ${failed.length} of ${legs.length} repos didn't: ${first.leg}: ${first.message}`, ok: false }
}
