import { onScopeDispose, reactive } from 'vue'

/** What changed since the last save, by the name of the field. */
export type Changes = Map<string, unknown>
/** The server's answer. 0 is none at all. */
export interface Reply { status: number; reason?: string }
/** Who is signed in now, compared with who opened the page. */
export type Account = 'same' | 'other' | 'nobody' | 'unknown'
export type SaveState = 'saved' | 'typing' | 'saving' | 'waiting' | 'signedOut' | 'otherAccount' | 'stopped'

const pause = 1
/** Whoever types without a pause is saved after this many seconds. */
const longest = 10
const again = [2, 5, 15, 30]
const ask = 5

// It also works without https, unlike crypto.randomUUID.
const newId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) => n.toString(16).padStart(2, '0')).join('')

/** Saves what somebody types. Only one request is on its way at a time. One that failed is sent
 * again with the same id, because the server may have done it. Nothing that was typed is ever
 * dropped here: when saving can't go on, `state` says so and the page keeps the text. */
export function useAutosave({ send, who }: { send: (changes: Changes, save: string) => Promise<Reply>; who: () => Promise<Account> }) {
  let typed: Changes = new Map()
  let sending: { changes: Changes; save: string } | undefined
  let running: Promise<boolean> | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let since = 0
  let tries = 0
  let over = false

  const plan = (seconds: number) => {
    clearTimeout(timer)
    if (!over) timer = setTimeout(() => void run(), seconds * 1000)
  }
  /** Sends one request. Says whether it was saved. */
  const run = () => (running ??= once().finally(() => (running = undefined)))
  async function once() {
    clearTimeout(timer)
    if (over || autosave.state === 'stopped') return false
    if (elsewhere() && !(await same())) return false
    if (!sending) {
      if (!typed.size) {
        autosave.state = 'saved'
        return true
      }
      sending = { changes: typed, save: newId() }
      typed = new Map()
      since = 0
    }
    autosave.state = 'saving'
    const reply = await send(sending.changes, sending.save).catch((): Reply => ({ status: 0 }))
    if (reply.status >= 200 && reply.status < 300) {
      sending = undefined
      tries = 0
      autosave.state = typed.size ? 'typing' : 'saved'
      if (typed.size) plan(pause)
      return true
    }
    if (reply.status === 401) {
      autosave.state = 'signedOut'
      plan(ask)
    } else if (reply.reason === 'account' || (reply.status === 404 && (await who()) === 'other')) {
      autosave.state = 'otherAccount'
      plan(ask)
    } else if ([400, 404, 409, 413].includes(reply.status)) {
      autosave.state = 'stopped'
      autosave.reason = reply.status === 404 ? 'gone' : reply.status === 409 ? (reply.reason ?? 'changed') : 'wrong'
    } else {
      autosave.state = 'waiting'
      plan(again[Math.min(tries++, again.length - 1)]!)
    }
    return false
  }
  async function same() {
    const now = await who()
    if (now === 'same') return true
    if (now !== 'unknown') autosave.state = now === 'other' ? 'otherAccount' : 'signedOut'
    plan(ask)
    return false
  }

  const elsewhere = () => ['signedOut', 'otherAccount'].includes(autosave.state)

  const autosave = reactive({
    state: 'saved' as SaveState,
    /** Why it stopped: changed, final, opened, ended, gone or wrong. */
    reason: '',
    change(key: string, value: unknown) {
      if (autosave.state === 'stopped') return
      typed.set(key, value)
      if (autosave.state === 'saved') autosave.state = 'typing'
      // What failed has a time of its own, and the rest goes after it.
      if (sending) return
      since ||= Date.now()
      plan(Math.max(0, Math.min(pause, longest - (Date.now() - since) / 1000)))
    },
    /** Something else than a save was refused, because another account is signed in. */
    otherAccount() {
      autosave.state = 'otherAccount'
      plan(ask)
    },
    /** Saves everything now. Says whether that worked. */
    async flush(): Promise<boolean> {
      if (running) await running
      while (sending || typed.size || elsewhere()) if (!(await run())) return false
      return true
    },
  })
  onScopeDispose(() => {
    over = true
    clearTimeout(timer)
  })
  return autosave
}
