import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../api/client'
import { i18n, matchLocale } from '../i18n'
import { useLocaleStore } from './locale'

describe('matchLocale', () => {
  it.each([
    [['de-AT', 'en'], 'de'],
    [['pt-PT'], 'pt-BR'],
    [['xx', 'he-IL'], 'he'],
    [['xx'], 'en'],
    [[], 'en'],
  ])('%j gives %s', (wanted, code) => {
    expect(matchLocale(wanted)).toBe(code)
  })
})

describe('locale store', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('switches the text, language and direction, and remembers the choice', async () => {
    await useLocaleStore().choose('he')
    expect(i18n.global.t('language.label')).toBe('שפה')
    expect(document.documentElement.lang).toBe('he')
    expect(document.documentElement.dir).toBe('rtl')

    setActivePinia(createPinia())
    expect(useLocaleStore().locale).toBe('he')
  })

  it('ignores a saved language that SereneHR does not have', () => {
    localStorage.setItem('serenehr.locale', 'xx')
    expect(useLocaleStore().locale).toBe(matchLocale(navigator.languages))
  })

  it('saved server language (including English) wins at sign-in without overwriting the server', async () => {
    const put = vi.spyOn(api, 'PUT').mockResolvedValue({ data: { email: true, language: 'en' } } as never)
    vi.spyOn(api, 'GET').mockResolvedValue({ data: { email: true, language: 'en' } } as never)
    const store = useLocaleStore()
    await store.choose('de')
    expect(store.locale).toBe('de')

    await store.syncOnSignIn()
    expect(store.locale).toBe('en')
    expect(put).not.toHaveBeenCalled()
  })

  it('does not write the browser language to the server when the user has no saved preference', async () => {
    const put = vi.spyOn(api, 'PUT').mockResolvedValue({ data: { email: true, language: null } } as never)
    vi.spyOn(api, 'GET').mockResolvedValue({ data: { email: true, language: null } } as never)
    const store = useLocaleStore()
    await store.choose('de')
    await store.syncOnSignIn()
    expect(store.locale).toBe('de')
    expect(put).not.toHaveBeenCalled()
  })

  it('persists a language change immediately only when chosen from the menu while signed in', async () => {
    const put = vi.spyOn(api, 'PUT').mockResolvedValue({ data: { email: true, language: 'fr' } } as never)
    await useLocaleStore().choose('fr', true)
    expect(put).toHaveBeenCalledWith('/api/serenehr/1/notification-preferences', { body: { language: 'fr' } })
  })

  it('applies a saved non-English server language on sign-in without echoing back a PUT', async () => {
    const put = vi.spyOn(api, 'PUT').mockResolvedValue({ data: { email: true, language: 'de' } } as never)
    vi.spyOn(api, 'GET').mockResolvedValue({ data: { email: true, language: 'de' } } as never)
    const store = useLocaleStore()
    await store.syncOnSignIn()
    expect(store.locale).toBe('de')
    expect(put).not.toHaveBeenCalled()
  })
})

