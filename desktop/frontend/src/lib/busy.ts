// Keep in sync with busyError in desktop/app.go.
const busyPrefix = 'Tandem is busy with '

// BusyError is an action refused while its change was held, with the call to
// run again once the change frees.
export class BusyError extends Error {
  change: string
  retry: () => Promise<unknown>

  constructor(message: string, change: string, retry: () => Promise<unknown>) {
    super(message)
    this.change = change
    this.retry = retry
  }
}

function changeOf(arg: unknown): string {
  return typeof arg === 'string' ? arg : ((arg as { id?: string } | null)?.id ?? '')
}

export function retryable<T extends object>(fns: T): T {
  return Object.fromEntries(Object.entries(fns).map(([name, fn]) => [name, (...args: unknown[]) => {
    const call = () => fn(...args)
    const out = call()
    if (!(out instanceof Promise)) return out
    return out.catch((e: unknown) => {
      const text = typeof e === 'string' ? e : e instanceof Error ? e.message : String(e)
      const change = changeOf(args[0])
      throw text.startsWith(busyPrefix) && change ? new BusyError(text, change, call) : e
    })
  }])) as T
}
