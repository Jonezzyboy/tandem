import { test } from 'node:test'
import assert from 'node:assert/strict'
import { BusyError, retryable } from './busy.ts'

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
  assert.equal(await e.retry(), 'synced DEV-1')
  const started = await api.start({ id: 'DEV-2' }).catch((e: unknown) => e)
  assert.equal((started as BusyError).change, 'DEV-2')
  assert.equal(await api.other('DEV-1').catch((e: unknown) => e), 'no such change')
})
