import { ref, watch, type Ref } from 'vue'
import { api, type Schemas } from '../api/client'
import { reasonOf, type Round } from './reviews'

/** Changes a round as it was when `version` was read. */
export const changeRound = ({ id, version }: Round, body: Omit<Schemas['ReviewRoundChange'], 'version'>) =>
  api.PATCH('/api/serenehr/1/review-rounds/{id}', { params: { path: { id } }, body: { ...body, version } })

/** Sends changes of a round for a form, and keeps why one was refused. `fill` puts the round into
 * the form: when it opens, and when the round was read again and nobody has typed or they asked
 * for it. Otherwise what they typed stays, and saving it is refused. */
export function useSaving(open: Ref<boolean>, round: () => Round | undefined, fill: () => void, dirty: () => boolean) {
  const reason = ref('')
  let filled: Round | undefined
  let wanted = false
  function begin() {
    filled = round()
    wanted = false
    reason.value = ''
    fill()
  }
  watch(open, (shown) => shown && begin())
  watch(round, () => open.value && (wanted || !dirty()) && begin())
  async function change(body: Omit<Schemas['ReviewRoundChange'], 'version'>) {
    reason.value = ''
    const reply = await changeRound(filled!, body)
    reason.value = reply.response.ok ? '' : reasonOf(reply.error)
    return reply
  }
  /** For FormDialog: whether the form itself says what is wrong. */
  function refused(status: number) {
    if (status === 400) reason.value = 'wrong'
    return !!reason.value
  }
  /** Before the round is read again, to replace what was typed. */
  const want = () => (wanted = true)
  return { reason, change, refused, want }
}
