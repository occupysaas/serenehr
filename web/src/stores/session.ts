import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api, onRefused, type Schemas, type User } from '../api/client'
import { keepsPage } from '../app/unsaved'
import { useLocaleStore } from './locale'

/** Who is signed in. The router loads it before the first page. It only decides
 * what to show: the server checks every request itself. */
export const useSessionStore = defineStore('session', () => {
  const status = ref<'unknown' | 'signedOut' | 'signedIn' | 'failed'>('unknown')
  const user = ref<User>()
  const access = ref<Schemas['OwnAccess']>()
  /** How many requests wait for the person. */
  const waiting = ref(0)
  /** How many unread notifications the person has. */
  const unread = ref(0)

  function set(who: User | null) {
    status.value = who ? 'signedIn' : 'signedOut'
    user.value = who ?? undefined
    if (!who) {
      access.value = undefined
      waiting.value = 0
      unread.value = 0
    }
  }
  async function enter(who: User | null) {
    if (who) access.value = (await api.GET('/api/serenehr/1/access').catch(() => undefined))?.data
    set(who)
    // No page has to wait for this.
    if (who) {
      void countWaiting()
      void countUnread()
      void useLocaleStore().syncOnSignIn()
    }
  }
  async function countWaiting() {
    const reply = await api.GET('/api/serenehr/1/approvals/waiting/count').catch(() => undefined)
    if (reply?.data && status.value === 'signedIn') waiting.value = reply.data.count
  }
  async function countUnread() {
    const reply = await api.GET('/api/serenehr/1/notifications').catch(() => undefined)
    if (reply?.data && status.value === 'signedIn') unread.value = reply.data.unread
  }
  /** Whether to show what needs a permission. */
  const can = (permission: Schemas['Permission']) => !!access.value?.permissions.includes(permission)
  // The session can end while a page is open. Any refused request shows that.
  onRefused(() => keepsPage() || set(null))
  /** Whether whoever opened the page is signed in now, perhaps in another window. */
  async function check(): Promise<'same' | 'other' | 'nobody' | 'unknown'> {
    const { data } = await api.GET('/api/serenehr/1/session').catch(() => ({ data: undefined }))
    if (!data) return 'unknown'
    return !data.user ? 'nobody' : data.user.id === user.value?.id ? 'same' : 'other'
  }

  async function load() {
    const { data } = await api.GET('/api/serenehr/1/session').catch(() => ({ data: undefined }))
    if (data) await enter(data.user)
    else status.value = 'failed'
  }

  async function signIn(email: string, password: string): Promise<'done' | 'wrong' | 'limited' | 'failed'> {
    try {
      const { data, response } = await api.POST('/api/serenehr/1/session', { body: { email, password } })
      if (data) await enter(data.user)
      return data ? 'done' : response.status === 401 ? 'wrong' : response.status === 429 ? 'limited' : 'failed'
    } catch {
      return 'failed'
    }
  }

  /** Says whether it worked, so nobody walks away from an open session. With `url`,
   * the browser should go there to sign out at the provider too. */
  async function signOut(): Promise<{ done: boolean; url?: string }> {
    const { data } = await api.DELETE('/api/serenehr/1/session').catch(() => ({ data: undefined }))
    if (data) set(null)
    return { done: !!data, url: data?.url }
  }

  return { status, user, access, waiting, unread, countWaiting, countUnread, can, check, load, signIn, signOut }
})
