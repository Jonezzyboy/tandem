const modifierKeys = new Set(['meta', 'control', 'alt', 'shift', 'capslock', 'fn'])

export function shortcutFromEvent(e: KeyboardEvent): string | null {
  const key = e.key.toLowerCase()
  if (modifierKeys.has(key)) return null
  const mods = [e.metaKey && 'meta', e.ctrlKey && 'ctrl', e.altKey && 'alt', e.shiftKey && 'shift'].filter(Boolean)
  // With Option held, e.key is the composed character; the physical key is steadier.
  const base = e.altKey && /^Key[A-Z]$|^Digit\d$/.test(e.code) ? e.code.slice(-1).toLowerCase() : key
  return [...mods, base].join('+')
}

// Owned by macOS or the app's jump-to-change keys; never assignable.
const reserved = new Set([
  'meta+q', 'meta+w', 'meta+h', 'meta+m', 'meta+c', 'meta+v', 'meta+x', 'meta+a', 'meta+z',
  'meta+shift+z', 'meta+tab', 'meta+ ', 'meta+alt+h',
  ...Array.from({ length: 9 }, (_, i) => `meta+${i + 1}`),
])

// unassignable explains why no action can have shortcut, or is "".
export function unassignable(shortcut: string): string {
  // ⌥ alone types characters (⌥3 is # on a UK keyboard).
  if (!shortcut.split('+').some((p) => p === 'meta' || p === 'ctrl')) return 'Include ⌘ or ⌃ so typing never triggers it'
  if (reserved.has(shortcut)) return 'Reserved by macOS or for jumping to a change'
  return ''
}

const glyphs: Record<string, string> = { meta: '⌘', ctrl: '⌃', alt: '⌥', shift: '⇧' }
const keyNames: Record<string, string> = {
  arrowup: '↑', arrowdown: '↓', arrowleft: '←', arrowright: '→', enter: '↩', escape: 'Esc',
  backspace: '⌫', delete: '⌦', tab: '⇥', ' ': 'Space',
}

export function keycaps(shortcut: string): string[] {
  if (!shortcut) return []
  const parts = shortcut.split('+')
  // "meta++" is a literal plus key.
  const key = shortcut.endsWith('++') ? '+' : parts[parts.length - 1]
  const mods = parts.slice(0, shortcut.endsWith('++') ? -2 : -1)
  return [...mods.map((m) => glyphs[m] ?? m), keyNames[key] ?? key.toUpperCase()]
}
