import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import type { Reply } from './patient'

type Read = '/api/serenehr/1/imports/bamboohr/person'
const reasons = ['key', 'forbidden', 'missing', 'moved', 'busy', 'down', 'unreadable', 'tooLarge', 'tooMany', 'cursor', 'stopped']

/** An account and a key for it. The key is only here, and only until the page forgets it. */
export function useAccount() {
  const { t } = useI18n()
  const site = ref('')
  const secret = ref('')
  const siteError = ref('')
  const keyError = ref('')
  watch(secret, () => (keyError.value = ''))
  watch(site, () => (siteError.value = ''))
  let stop = new AbortController()
  onBeforeUnmount(() => {
    stop.abort()
    secret.value = ''
  })
  const why = (reason: string) => t(reasons.includes(reason) ? `bamboohrProblem.${reason}` : 'error.connection')

  /** One request to BambooHR, through our server. */
  async function ask(route: string, body: object): Promise<Reply> {
    const reply = await api.POST(`/api/serenehr/1/imports/bamboohr/${route}` as Read, { body: { site: site.value, key: secret.value, ...body } as never, signal: stop.signal }).catch(() => undefined)
    if (reply?.data) return { data: reply.data }
    const fields = reply?.error?.error?.fields
    // Without a reason our own server refused it, and trying again wouldn't help.
    return { reason: fields?.reason ?? (reply && reply.response.status < 500 ? 'refused' : 'down'), wait: Number(fields?.wait) || undefined }
  }

  /** Says beside the fields why an account can't be connected, or returns it for the page. */
  function refuse(status: number | undefined, about: { site?: string; key?: string; reason?: string }) {
    if (about.site || about.reason === 'moved' || about.reason === 'missing') siteError.value = t('bamboohr.wrongSite')
    else if (about.key || about.reason === 'key' || about.reason === 'forbidden') keyError.value = why(about.reason ?? 'key')
    else return status === 403 ? t('imports.forbidden') : why(about.reason ?? '')
    return ''
  }
  return {
    site, secret, siteError, keyError, why, ask, refuse,
    /** A signal for reading from now on. */
    begin: () => (stop = new AbortController()).signal,
    stop: () => stop.abort(),
  }
}

export type Parts = Schemas['BambooHRParts']
/** What was imported already and what may be. With an account it also says who came from it. */
export const partsOf = async (site?: string) => (await api.GET('/api/serenehr/1/imports/bamboohr/parts', { params: { query: site ? { site } : {} } }).catch(() => undefined))?.data

/** What was read and chosen, as a form. */
export function form(snapshot: string, chosen?: object) {
  const all = new FormData()
  if (chosen) all.set('choices', JSON.stringify(chosen))
  all.set('snapshot', snapshot)
  return { body: {} as never, bodySerializer: () => all }
}
