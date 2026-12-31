import type { Result } from './imports'

interface Reply { data?: Result; error?: unknown; response: Response }
const wait = (ms: number) => new Promise((then) => setTimeout(then, ms))

/** Previews or imports. Another import often takes only a moment, so this tries again for a while.
 * `message` is the key of a text, and `fields` say what the server didn't like. */
export async function send(post: () => Promise<Reply>) {
  for (let tries = 1; ; tries++) {
    const reply = await post().catch(() => undefined)
    const status = reply?.response.status
    const changed = status === 409 ? (reply!.error as { result?: Result } | undefined)?.result : undefined
    const running = status === 409 && !changed
    if (running && tries < 8) {
      await wait(1000)
      continue
    }
    const fields = (reply?.error as { error?: { fields?: Record<string, string> } } | undefined)?.error?.fields ?? {}
    return { data: reply?.data, changed, status, fields, message: running ? 'imports.running' : status === 503 ? 'imports.tooLong' : status === 403 ? 'imports.forbidden' : 'error.connection' }
  }
}
