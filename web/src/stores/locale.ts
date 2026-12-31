import { defineStore } from 'pinia'
import { ref, watch } from 'vue'
import { api } from '../api/client'
import { i18n, languages, loadLanguage, matchLocale, type Locale } from '../i18n'

const KEY = 'serenehr.locale'

function saved(): Locale | undefined {
  try {
    const value = localStorage.getItem(KEY)
    return languages.find((l) => l.code === value)?.code
  } catch {
    return undefined // storage can be blocked
  }
}

export const useLocaleStore = defineStore('locale', () => {
  const locale = ref<Locale>(saved() ?? matchLocale(navigator.languages))

  watch(
    locale,
    (code) => {
      i18n.global.locale.value = code
      document.documentElement.lang = code
      document.documentElement.dir = languages.find((l) => l.code === code)?.dir ?? 'ltr'
    },
    { immediate: true, flush: 'sync' },
  )

  const failed = ref(false)
  let request = 0

  async function start() {
    try {
      await loadLanguage(locale.value)
    } catch {
      await loadLanguage('en')
      locale.value = 'en'
      failed.value = true
    }
  }

  async function choose(code: Locale, sync = false) {
    const id = ++request
    failed.value = false
    try {
      await loadLanguage(code)
    } catch {
      if (id === request) failed.value = true
      return
    }
    if (id !== request) return
    locale.value = code
    try {
      localStorage.setItem(KEY, code)
    } catch {
      // The choice still holds until the page closes.
    }
    if (sync) {
      void api.PUT('/api/serenehr/1/notification-preferences', { body: { language: code } }).catch(() => undefined)
    }
  }

  async function syncOnSignIn() {
    const reply = await api.GET('/api/serenehr/1/notification-preferences').catch(() => undefined)
    const serverLang = reply?.data?.language
    if (serverLang && languages.some((l) => l.code === serverLang) && serverLang !== locale.value) {
      await choose(serverLang as Locale, false)
    }
  }

  return { locale, choose, start, failed, syncOnSignIn }
})
