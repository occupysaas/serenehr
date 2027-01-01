import { ref } from 'vue'
import { api, type Schemas } from '../api/client'
import { reasonOf, type Round } from './reviews'

/** Sends changes of a round for a form, and keeps why one was refused. */
export function useSaving(round: () => Round | undefined) {
  const reason = ref('')
  async function change(body: Omit<Schemas['ReviewRoundChange'], 'version'>) {
    reason.value = ''
    const { id, version } = round()!
    const reply = await api.PATCH('/api/serenehr/1/review-rounds/{id}', { params: { path: { id } }, body: { ...body, version } })
    reason.value = reply.response.ok ? '' : reasonOf(reply.error)
    return reply
  }
  /** For FormDialog: whether the form itself says what is wrong. */
  function refused(status: number) {
    if (status === 400) reason.value = 'wrong'
    return !!reason.value
  }
  return { reason, change, refused }
}
