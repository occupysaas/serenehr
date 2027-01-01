/** What our server answers: the data, or why there is none. `wait` is in seconds. */
export interface Reply { data?: unknown; reason?: string; wait?: number }
export interface Progress { done: number; of: number; waiting?: number }

/** Reading ended early. `reason` is why. */
export class Stopped extends Error {
  constructor(readonly reason: string) {
    super(reason)
  }
}

/** The server takes 32 MiB, also with what is around the parts. */
export const mostBytes = 32 * 1024 * 1024 - 16 * 1024
export const size = (data: unknown) => new Blob([JSON.stringify(data)]).size

const pauses = [5, 10, 20, 40, 60]
const pause = (seconds: number, signal: AbortSignal) => new Promise<void>((then) => {
  const end = () => {
    clearTimeout(timer)
    signal.removeEventListener('abort', end)
    then()
  }
  const timer = setTimeout(end, seconds * 1000)
  signal.addEventListener('abort', end)
})

/** Asks until there is an answer. It waits as long as BambooHR says, or longer each time, and gives up
 * after no answer three times. `on` hears how long it waits, and nothing when it goes on. */
export async function patiently<T>(ask: () => Promise<Reply>, on: (waiting?: number) => void, signal: AbortSignal): Promise<T> {
  for (let busy = 0, down = 0; ;) {
    if (signal.aborted) throw new Stopped('stopped')
    const { data, reason = 'down', wait } = await ask()
    if (signal.aborted) throw new Stopped('stopped')
    if (data) return data as T
    if (reason !== 'busy' && reason !== 'down' || reason === 'down' && ++down === 3) throw new Stopped(reason)
    const seconds = wait ?? pauses[Math.min(reason === 'busy' ? busy++ : down - 1, pauses.length - 1)]!
    on(seconds)
    await pause(seconds, signal)
    if (!signal.aborted) on()
  }
}

/** Whether another key is needed. It can see other things, so reading starts again. */
export const needsKey = (e: unknown) => e instanceof Stopped && (e.reason === 'key' || e.reason === 'forbidden')
