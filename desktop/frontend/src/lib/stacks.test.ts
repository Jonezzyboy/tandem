import { test } from 'node:test'
import assert from 'node:assert/strict'
import { group, landed, stackName, top } from './stacks.ts'
import type { ChangeSummary } from './types.ts'

const c = (id: string, part = 0, parent = '', merged = false) => ({ id, part, parent, merged }) as ChangeSummary

test('group keeps a stack together where its first part sits, bottom part first', () => {
  const entries = group([c('B-3', 3, 'B-2'), c('A'), c('B', 1), c('B-2', 2, 'B', true), c('C')])
  assert.deepEqual(entries.map((e) => [e.key, e.parts.map((p) => p.id)]), [
    ['B', ['B', 'B-2', 'B-3']],
    ['A', ['A']],
    ['C', ['C']],
  ])
  assert.equal(top(entries[0]).id, 'B-3')
  assert.equal(landed(entries[0]), false)
})

test('a part whose parent is gone starts its own stack, and a fully merged stack opens on its top part', () => {
  const [e] = group([c('X-2', 1, 'X', true), c('X-3', 2, 'X-2', true)])
  assert.equal(e.key, 'X-2')
  assert.equal(landed(e), true)
  assert.equal(top(e).id, 'X-3')
})

test('a stack is named by its own name, else by its first part title', () => {
  const [e] = group([{ ...c('S', 1), title: 'First part' }, c('S-2', 2, 'S')])
  assert.equal(stackName(e), 'First part')
  e.parts[0].stackTitle = 'Settings UI'
  assert.equal(stackName(e), 'Settings UI')
})
