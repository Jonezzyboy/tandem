export interface DiffRow {
  kind: 'hunk' | 'add' | 'del' | 'ctx' | 'note'
  line: number | null
  text: string
}

// diffRows lays a file's unified diff out as rows, numbering each by its line
// in the new file, or the old one for a deletion. File headers are dropped.
export function diffRows(patch: string): DiffRow[] {
  const rows: DiffRow[] = []
  let oldLine = 0
  let newLine = 0
  let inHunk = false
  for (const text of patch.split('\n')) {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(text)
    if (hunk) {
      inHunk = true
      oldLine = Number(hunk[1])
      newLine = Number(hunk[2])
      rows.push({ kind: 'hunk', line: null, text })
    } else if (!inHunk) {
      continue
    } else if (text.startsWith('+')) {
      rows.push({ kind: 'add', line: newLine++, text: text.slice(1) })
    } else if (text.startsWith('-')) {
      rows.push({ kind: 'del', line: oldLine++, text: text.slice(1) })
    } else if (text.startsWith('\\')) {
      rows.push({ kind: 'note', line: null, text })
    } else {
      rows.push({ kind: 'ctx', line: newLine, text: text.slice(1) })
      oldLine++
      newLine++
    }
  }
  return rows
}

// fingerprint changes whenever a patch does, so a file marked viewed comes
// back unviewed once it changes again.
export function fingerprint(patch: string): string {
  let h = 5381
  for (let i = 0; i < patch.length; i++) h = ((h * 33) ^ patch.charCodeAt(i)) >>> 0
  return `${patch.length}:${h.toString(36)}`
}

// groupByDir groups items by the folder of their path, in order of first appearance.
export function groupByDir<T>(items: T[], path: (t: T) => string): { dir: string; items: T[] }[] {
  const groups = new Map<string, T[]>()
  for (const it of items) {
    const p = path(it)
    const dir = p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : ''
    groups.set(dir, [...(groups.get(dir) ?? []), it])
  }
  return [...groups].map(([dir, items]) => ({ dir, items }))
}
