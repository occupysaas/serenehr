interface Reply<R> { data?: R; error?: unknown; response: Response }
const wait = (ms: number) => new Promise((then) => setTimeout(then, ms))

/** Previews or imports. Another import often takes only a moment, so this tries again for a while.
 * `message` is the key of a text, and `fields` say what the server didn't like. */
export async function send<R>(post: () => Promise<Reply<R>>) {
  for (let tries = 1; ; tries++) {
    const reply = await post().catch(() => undefined)
    const status = reply?.response.status
    const changed = status === 409 ? (reply!.error as { result?: R } | undefined)?.result : undefined
    const fields = (reply?.error as { error?: { fields?: Record<string, string> } } | undefined)?.error?.fields ?? {}
    // With a reason, waiting wouldn't help.
    const running = status === 409 && !changed && !fields.reason
    if (running && tries < 8) {
      await wait(1000)
      continue
    }
    return { data: reply?.data, changed, status, fields, message: running ? 'imports.running' : status === 503 ? 'imports.tooLong' : status === 403 ? 'imports.forbidden' : 'error.connection' }
  }
}
