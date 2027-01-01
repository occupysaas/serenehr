import { effectScope } from 'vue'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { useAutosave, type Account, type Changes, type Reply } from './autosave'

beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())

/** A server whose answers the test gives one by one. */
function begin() {
  const sent: { changes: Record<string, unknown>; save: string; answer: (reply: Reply) => Promise<void> }[] = []
  let account: Account = 'same'
  const scope = effectScope()
  const autosave = scope.run(() => useAutosave({
    send: (changes: Changes, save: string) => new Promise<Reply>((done) => sent.push({
      changes: Object.fromEntries(changes), save,
      answer: async (reply) => { done(reply); await vi.advanceTimersByTimeAsync(0) },
    })),
    who: async () => account,
  }))!
  return { autosave, sent, scope, be: (who: Account) => (account = who) }
}
const wait = (seconds: number) => vi.advanceTimersByTimeAsync(seconds * 1000)
const ok = { status: 200 }

test('saves a second after the last key, and only what changed', async () => {
  const { autosave, sent } = begin()
  expect(autosave.state).toBe('saved')
  autosave.change('a', 'F')
  await wait(0.9)
  autosave.change('a', 'Fi')
  await wait(0.9)
  expect(sent).toHaveLength(0)
  expect(autosave.state).toBe('typing')
  await wait(0.1)
  expect(sent[0]!.changes).toEqual({ a: 'Fi' })
  expect(autosave.state).toBe('saving')
  await sent[0]!.answer(ok)
  expect(autosave.state).toBe('saved')
  await wait(60)
  expect(sent).toHaveLength(1)
})

test('somebody who never stops typing is saved too', async () => {
  const { autosave, sent } = begin()
  for (let i = 0; i < 24; i++) {
    autosave.change('a', `${i}`)
    await wait(0.5)
  }
  expect(sent).toHaveLength(1)
})

test('sends one request at a time, and what was typed meanwhile with the next', async () => {
  const { autosave, sent } = begin()
  autosave.change('a', '1')
  await wait(1)
  autosave.change('a', '2')
  autosave.change('b', '1')
  await wait(5)
  expect(sent).toHaveLength(1)
  await sent[0]!.answer(ok)
  expect(autosave.state).toBe('typing')
  await wait(1)
  expect(sent[1]!.changes).toEqual({ a: '2', b: '1' })
  expect(sent[1]!.save).not.toBe(sent[0]!.save)
})

test.each([0, 500, 429])('sends the same again after %i', async (status) => {
  const { autosave, sent } = begin()
  autosave.change('a', '1')
  await wait(1)
  await sent[0]!.answer({ status })
  expect(autosave.state).toBe('waiting')
  autosave.change('a', '2')
  await wait(1.9)
  expect(sent).toHaveLength(1)
  for (const [n, seconds] of [0.1, 5, 15, 30, 30].entries()) {
    await wait(seconds)
    expect(sent).toHaveLength(n + 2)
    expect(sent[n + 1]!.save).toBe(sent[0]!.save)
    expect(sent[n + 1]!.changes).toEqual({ a: '1' })
    await sent[n + 1]!.answer({ status })
  }
  // Back online: at once.
  void autosave.flush()
  await wait(0)
  await sent[6]!.answer(ok)
  await wait(0)
  expect(sent[7]!.changes).toEqual({ a: '2' })
  await sent[7]!.answer(ok)
  expect(autosave.state).toBe('saved')
})

test.each([['changed', 409], ['ended', 409], ['gone', 404], ['wrong', 400]])('stops when it is %s', async (reason, status) => {
  const { autosave, sent } = begin()
  autosave.change('a', '1')
  await wait(1)
  await sent[0]!.answer({ status, ...(status === 409 && { reason }) })
  expect([autosave.state, autosave.reason]).toEqual(['stopped', reason])
  autosave.change('a', '2')
  await wait(60)
  expect(sent).toHaveLength(1)
  expect(await autosave.flush()).toBe(false)
})

test('goes on once the same person is signed in again', async () => {
  const { autosave, sent, be } = begin()
  autosave.change('a', '1')
  await wait(1)
  be('nobody')
  await sent[0]!.answer({ status: 401 })
  expect(autosave.state).toBe('signedOut')
  autosave.change('b', '2')
  await wait(20)
  expect(sent).toHaveLength(1)
  be('other')
  await wait(5)
  expect(autosave.state).toBe('otherAccount')
  await wait(20)
  expect(sent).toHaveLength(1)
  be('unknown')
  await wait(5)
  expect(autosave.state).toBe('otherAccount')
  be('same')
  await wait(5)
  expect(sent[1]!.save).toBe(sent[0]!.save)
  await sent[1]!.answer(ok)
  await wait(1)
  await sent[2]!.answer(ok)
  expect(autosave.state).toBe('saved')
})

test('a refusal because of another account isn’t the end', async () => {
  const { autosave, sent, be } = begin()
  autosave.change('a', '1')
  await wait(1)
  be('other')
  await sent[0]!.answer({ status: 404 })
  expect(autosave.state).toBe('otherAccount')
  be('same')
  await wait(5)
  expect(sent).toHaveLength(2)
})

test('flush waits for what runs and sends the rest', async () => {
  const { autosave, sent } = begin()
  expect(await autosave.flush()).toBe(true)
  autosave.change('a', '1')
  await wait(1)
  autosave.change('a', '2')
  let done: boolean | undefined
  void autosave.flush().then((all) => (done = all))
  await wait(0)
  expect(sent).toHaveLength(1)
  await sent[0]!.answer(ok)
  expect(sent[1]!.changes).toEqual({ a: '2' })
  expect(done).toBeUndefined()
  await sent[1]!.answer({ status: 0 })
  expect(done).toBe(false)
  expect(autosave.state).toBe('waiting')
})

test('nothing is sent after the page is gone', async () => {
  const { autosave, sent, scope } = begin()
  autosave.change('a', '1')
  scope.stop()
  await wait(60)
  expect(sent).toHaveLength(0)
})

test('the server says that another account is signed in: the words wait for their writer', async () => {
  const { autosave, sent, be } = begin()
  autosave.change('a', '1')
  await wait(1)
  be('other')
  await sent[0]!.answer({ status: 409, reason: 'account' })
  expect(autosave.state).toBe('otherAccount')
  await wait(20)
  expect(sent).toHaveLength(1)
  be('same')
  await wait(5)
  expect(sent[1]!.changes).toEqual({ a: '1' })
  await sent[1]!.answer(ok)
  expect(autosave.state).toBe('saved')
})

test('another account shows also when nothing is to be saved', async () => {
  const { autosave, sent, be } = begin()
  be('other')
  autosave.otherAccount()
  expect(autosave.state).toBe('otherAccount')
  expect(await autosave.flush()).toBe(false)
  be('same')
  await wait(5)
  expect(autosave.state).toBe('saved')
  expect(sent).toHaveLength(0)
})
