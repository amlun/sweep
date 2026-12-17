import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import en from './locales/en'
import zh from './locales/zh'
import type { Locale, Messages } from './types'

export type { Locale, Messages, SceneId, ToolId } from './types'

const catalogs: Record<Locale, Messages> = { en, zh }
const storageKey = 'sweep.website.locale'
const supported: Locale[] = ['en', 'zh']

export function isLocale(value: string | null | undefined): value is Locale {
  return value === 'en' || value === 'zh'
}

export function resolveLocale(tag: string | null | undefined): Locale | null {
  if (!tag) return null
  const lower = tag.toLowerCase()
  if (lower === 'zh' || lower.startsWith('zh-') || lower.startsWith('zh_')) return 'zh'
  if (lower === 'en' || lower.startsWith('en-') || lower.startsWith('en_')) return 'en'
  return null
}

/** Browser/system language; unsupported tags fall back to English. */
export function detectLocale(): Locale {
  if (typeof navigator === 'undefined') return 'en'
  const candidates = [...(navigator.languages ?? []), navigator.language]
  for (const tag of candidates) {
    const matched = resolveLocale(tag)
    if (matched) return matched
  }
  return 'en'
}

export function readStoredLocale(): Locale | null {
  try {
    return resolveLocale(localStorage.getItem(storageKey))
  } catch {
    return null
  }
}

export function initialLocale(): Locale {
  return readStoredLocale() ?? detectLocale()
}

export function htmlLang(locale: Locale): string {
  return locale === 'zh' ? 'zh-CN' : 'en'
}

export function applyDocumentLocale(locale: Locale, messages: Messages = catalogs[locale]) {
  if (typeof document === 'undefined') return
  document.documentElement.lang = htmlLang(locale)
  document.title = messages.meta.title
  const description = document.querySelector('meta[name="description"]')
  if (description) description.setAttribute('content', messages.meta.description)
  const ogTitle = document.querySelector('meta[property="og:title"]')
  if (ogTitle) ogTitle.setAttribute('content', messages.meta.ogTitle)
  const ogDescription = document.querySelector('meta[property="og:description"]')
  if (ogDescription) ogDescription.setAttribute('content', messages.meta.ogDescription)
}

type LocaleContextValue = {
  locale: Locale
  messages: Messages
  setLocale: (locale: Locale) => void
  available: Locale[]
}

const LocaleContext = createContext<LocaleContextValue | null>(null)

export function LocaleProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(() => initialLocale())
  const messages = catalogs[locale]

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next)
    try {
      localStorage.setItem(storageKey, next)
    } catch {
      /* ignore quota / private mode */
    }
  }, [])

  useEffect(() => {
    applyDocumentLocale(locale, messages)
  }, [locale, messages])

  const value = useMemo(
    () => ({ locale, messages, setLocale, available: supported }),
    [locale, messages, setLocale],
  )

  return <LocaleContext.Provider value={value}>{children}</LocaleContext.Provider>
}

export function useLocale() {
  const ctx = useContext(LocaleContext)
  if (!ctx) throw new Error('useLocale must be used within LocaleProvider')
  return ctx
}

export function useMessages() {
  return useLocale().messages
}
