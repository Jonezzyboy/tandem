const modifierKeys = new Set(['meta', 'control', 'alt', 'shift', 'capslock', 'fn'])

export function shortcutFromEvent(e: KeyboardEvent): string | null {
  const key = e.key.toLowerCase()
  if (modifierKeys.has(key)) return null
  const mods = [e.metaKey && 'meta', e.ctrlKey && 'ctrl', e.altKey && 'alt', e.shiftKey && 'shift'].filter(Boolean)
  // With Option held, e.key is the composed character; the physical key is steadier.
  const base = e.altKey && /^Key[A-Z]$|^Digit\d$/.test(e.code) ? e.code.slice(-1).toLowerCase() : key
  return [...mods, base].join('+')
}
