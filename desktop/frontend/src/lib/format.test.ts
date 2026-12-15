import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bareTitle, plainLine, slackMessage } from './format.ts'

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

test('slackMessage lists PRs in merge order, or inlines a single one', () => {
  const prs = [
    { repo: 'acme/web', url: 'https://g/web/1', level: 1 },
    { repo: 'acme/api', url: 'https://g/api/2', level: 0 },
    { repo: 'acme/docs', url: '', level: 0 },
  ]
  assert.equal(slackMessage('DEV-1', 'DEV-1: Retries', prs), 'DEV-1 - Retries:\n• api: https://g/api/2\n• web: https://g/web/1')
  assert.equal(slackMessage('DEV-1', '', prs.slice(1)), 'DEV-1: https://g/api/2')
  assert.equal(slackMessage('DEV-1', 'x', prs.slice(2)), '')
})
