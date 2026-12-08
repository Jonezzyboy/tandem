import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bareTitle } from './format.ts'

test('bareTitle drops the prefix only as a whole word', () => {
  assert.equal(bareTitle('DEV-1: Retries', 'DEV-1'), 'Retries')
  assert.equal(bareTitle('auth authentication overhaul', 'auth'), 'authentication overhaul')
  assert.equal(bareTitle('authentication overhaul', 'auth'), 'authentication overhaul')
  assert.equal(bareTitle('fixes login', 'fix'), 'fixes login')
  assert.equal(bareTitle('DEV-1', 'DEV-1'), '')
})
