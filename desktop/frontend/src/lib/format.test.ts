import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bareTitle, plainLine } from './format.ts'

test('bareTitle drops the prefix only as a whole word', () => {
  assert.equal(bareTitle('DEV-1: Retries', 'DEV-1'), 'Retries')
  assert.equal(bareTitle('auth authentication overhaul', 'auth'), 'authentication overhaul')
  assert.equal(bareTitle('authentication overhaul', 'auth'), 'authentication overhaul')
  assert.equal(bareTitle('fixes login', 'fix'), 'fixes login')
  assert.equal(bareTitle('DEV-1', 'DEV-1'), '')
})

test('plainLine drops colour codes and overwritten progress', () => {
  assert.equal(plainLine('\x1b[32m✓\x1b[39m built in 4.12s'), '✓ built in 4.12s')
  assert.equal(plainLine('10%\r50%\rdone'), 'done')
  assert.equal(plainLine('plain'), 'plain')
})
