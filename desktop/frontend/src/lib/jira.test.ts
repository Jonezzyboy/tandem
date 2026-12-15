import { test } from 'node:test'
import assert from 'node:assert/strict'
import { keyInBranch, looksShared, parseTicket } from './jira.ts'

// The same cases as TestParse and TestKeyInBranch in internal/jira.
test('parseTicket agrees with jira.Parse', () => {
  const cases: Record<string, string> = {
    'https://chive.atlassian.net/browse/DEV-3346': 'https://chive.atlassian.net/browse/DEV-3346',
    ' https://chive.atlassian.net/browse/dev-12?focusedCommentId=1 ': 'https://chive.atlassian.net/browse/DEV-12',
    'https://chive.atlassian.net/jira/software/projects/DEV/boards/1?selectedIssue=DEV-7': 'https://chive.atlassian.net/browse/DEV-7',
  }
  for (const [input, want] of Object.entries(cases)) assert.equal(parseTicket(input)?.url, want, input)
  for (const input of ['DEV-1', 'https://chive.atlassian.net/browse/', 'https://github.com/a/b/pull/1', 'ftp://x/browse/DEV-1']) {
    assert.equal(parseTicket(input), null, input)
  }
})

test('keyInBranch agrees with jira.KeyInBranch', () => {
  const cases: Record<string, string> = {
    'DEV-123': 'DEV-123',
    'feature/DEV-123': 'DEV-123',
    'feature/DEV-123-user-login': 'DEV-123',
    'dev-42_fix': 'DEV-42',
    'bugfix/PAY2-7/retry': 'PAY2-7',
    'fix-login-2': '',
    'feature/user-identity-mapping': '',
    'DEV-': '',
    'xDEV-12': 'XDEV-12',
    'D-1': '',
  }
  for (const [input, want] of Object.entries(cases)) assert.equal(keyInBranch(input), want, input)
})

test('looksShared tells a tester link from a Jira link or key', () => {
  assert.ok(looksShared(' tandem://test?c=abc '))
  assert.ok(looksShared('https://jonezzyboy.github.io/tandem/test#abc'))
  assert.ok(looksShared('a'.repeat(40)))
  assert.ok(!looksShared('DEV-123'))
  assert.ok(!looksShared('https://x.atlassian.net/browse/DEV-123'))
  assert.ok(!looksShared('a'.repeat(39)))
})
