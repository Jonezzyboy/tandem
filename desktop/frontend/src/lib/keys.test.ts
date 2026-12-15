import { test } from 'node:test'
import assert from 'node:assert/strict'
import { keycaps, shortcutFromEvent, unassignable } from './keys.ts'

const ev = (key: string, mods: Partial<KeyboardEvent> = {}, code = '') =>
  ({ key, code, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...mods }) as KeyboardEvent

test('shortcutFromEvent orders modifiers and ignores modifier-only presses', () => {
  assert.equal(shortcutFromEvent(ev('K', { metaKey: true, shiftKey: true })), 'meta+shift+k')
  assert.equal(shortcutFromEvent(ev('Shift', { shiftKey: true })), null)
  assert.equal(shortcutFromEvent(ev('ArrowUp', { ctrlKey: true })), 'ctrl+arrowup')
})

test('shortcutFromEvent reads the physical key when Option composes a character', () => {
  assert.equal(shortcutFromEvent(ev('#', { metaKey: true, altKey: true }, 'Digit3')), 'meta+alt+3')
  assert.equal(shortcutFromEvent(ev('ø', { altKey: true, ctrlKey: true }, 'KeyO')), 'ctrl+alt+o')
})

test('keycaps shows glyphs, named keys and a literal plus', () => {
  assert.deepEqual(keycaps('meta+shift+k'), ['⌘', '⇧', 'K'])
  assert.deepEqual(keycaps('ctrl+arrowup'), ['⌃', '↑'])
  assert.deepEqual(keycaps('meta++'), ['⌘', '+'])
  assert.deepEqual(keycaps(''), [])
})

test('unassignable refuses shortcuts typing or macOS would take', () => {
  assert.equal(unassignable('meta+shift+k'), '')
  assert.equal(unassignable('ctrl+alt+o'), '')
  assert.match(unassignable('alt+3'), /Include ⌘ or ⌃/)
  assert.match(unassignable('shift+k'), /Include ⌘ or ⌃/)
  assert.match(unassignable('meta+q'), /Reserved/)
  assert.match(unassignable('meta+4'), /Reserved/)
})
