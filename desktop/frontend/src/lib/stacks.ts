import type { ChangeSummary } from './types'

// An entry is one row of the sidebar: a change on its own, or every part of a
// stack, bottom part first.
export interface Entry {
  key: string
  parts: ChangeSummary[]
}

// group folds stacked parts into one entry, placed where its first part sits
// in changes' order.
export function group(changes: ChangeSummary[]): Entry[] {
  const byId = new Map(changes.map((c) => [c.id, c]))
  const rootOf = (c: ChangeSummary) => {
    const seen = new Set<string>()
    while (c.parent && byId.has(c.parent) && !seen.has(c.id)) {
      seen.add(c.id)
      c = byId.get(c.parent)!
    }
    return c.id
  }
  const entries = new Map<string, Entry>()
  for (const c of changes) {
    const key = c.part ? rootOf(c) : c.id
    let e = entries.get(key)
    if (!e) entries.set(key, (e = { key, parts: [] }))
    e.parts.push(c)
  }
  for (const e of entries.values()) e.parts.sort((a, b) => a.part - b.part)
  return [...entries.values()]
}

export const landed = (e: Entry) => e.parts.every((p) => p.merged)

// top is the part a stack opens on: the highest one still in flight.
export function top(e: Entry): ChangeSummary {
  for (let i = e.parts.length - 1; i >= 0; i--) if (!e.parts[i].merged) return e.parts[i]
  return e.parts[e.parts.length - 1]
}

// stackName is what a stack is called: its own name, or its first part's title.
export const stackName = (e: Entry) => e.parts[0].stackTitle || e.parts[0].title
