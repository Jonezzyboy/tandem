import { test } from 'node:test'
import assert from 'node:assert/strict'
import { BusyError, queuedSummary, retryable } from './busy.ts'

test('a busy refusal carries its change and a call that runs again', async () => {
  let calls = 0
  const api = retryable({
    sync: async (id: string) => {
      calls++
      if (calls === 1) throw 'Tandem is busy with the merge train on this change'
      return `synced ${id}`
    },
    start: async (_req: { id: string }) => { throw 'Tandem is busy with a sync on this change' },
    other: async (_id: string) => { throw 'no such change' },
  })
  const e = await api.sync('DEV-1').catch((e: unknown) => e)
  assert.ok(e instanceof BusyError)
  assert.equal(e.change, 'DEV-1')
  assert.equal(e.action, 'sync')
  assert.equal(await e.retry(), 'synced DEV-1')
  const started = await api.start({ id: 'DEV-2' }).catch((e: unknown) => e)
  assert.equal((started as BusyError).change, 'DEV-2')
  assert.equal(await api.other('DEV-1').catch((e: unknown) => e), 'no such change')
})

test('a queued action reports its outcome, and the first repo it failed in', () => {
  assert.deepEqual(queuedSummary('sync', 'the merge train', [{ leg: 'api', ok: true, message: 'rebased' }]),
    { text: 'Sync ran once the merge train finished', ok: true })
  assert.deepEqual(queuedSummary('switchTo', 'a sync', [{ leg: 'api', ok: true, message: 'on DEV-1' }, { leg: 'web', ok: false, message: 'stayed put: 2 uncommitted files' }]),
    { text: "Switching branches ran once a sync finished, but 1 of 2 repos didn't: web: stayed put: 2 uncommitted files", ok: false })
  assert.equal(queuedSummary('setLegBranch', 'a sync', undefined).text, 'Set leg branch ran once a sync finished')
})
