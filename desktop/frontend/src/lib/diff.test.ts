import { test } from 'node:test'
import assert from 'node:assert/strict'
import { diffRows, fingerprint } from './diff.ts'

test('diffRows numbers lines by the side they belong to', () => {
  const patch = [
    'diff --git a/x.go b/x.go',
    '--- a/x.go',
    '+++ b/x.go',
    '@@ -10,3 +10,3 @@ func x() {',
    ' a',
    '-b',
    '+c',
    ' d',
    '\\ No newline at end of file',
  ].join('\n')
  assert.deepEqual(diffRows(patch).map((r) => [r.kind, r.line, r.text]), [
    ['hunk', null, '@@ -10,3 +10,3 @@ func x() {'],
    ['ctx', 10, 'a'],
    ['del', 11, 'b'],
    ['add', 11, 'c'],
    ['ctx', 12, 'd'],
    ['note', null, '\\ No newline at end of file'],
  ])
})

test('fingerprint changes with the patch', () => {
  assert.equal(fingerprint('a'), fingerprint('a'))
  assert.notEqual(fingerprint('a'), fingerprint('b'))
})
