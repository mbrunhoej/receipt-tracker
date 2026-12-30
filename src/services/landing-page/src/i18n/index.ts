import { computed, ref } from 'vue'

import { readCookie, writeCookie } from '../cookies'
import { da } from './da'
import { en, type Messages } from './en'

/**
 * The languages of the app, by the code that starts their addresses, such as /da/home. To add one,
 * copy en.ts, translate it and add it here, and add its code to LANGUAGES in metrics.js.
 */
const messages = { en, da } satisfies Record<string, Messages>

export type { Messages }
export type Language = keyof typeof messages

/**
 * A text that is kept, such as an error, and is looked up when it is shown. A string would stay in
 * the old language when the user switches.
 */
export type Text = (t: Messages) => string

export const languages = Object.keys(messages) as Language[]

const cookieName = 'language'
const cookieSeconds = 365 * 24 * 60 * 60

const current = ref<Language>('en')

/** The language being shown. The address decides it, so only the router changes it. */
export const language = computed(() => current.value)

/** All texts in the language being shown. */
export const t = computed<Messages>(() => messages[current.value])

export function languageName(code: Language): string {
  return messages[code].languageName
}

/** Finds the language for a code such as da, DA or da-DK. */
export function findLanguage(code: string): Language | undefined {
  const [primary] = code.toLowerCase().split('-')
  return languages.find((known) => known === primary)
}

/** For addresses without a language: the one used last, else the browser's, else English. */
export function preferredLanguage(): Language {
  for (const code of [readCookie(cookieName), ...navigator.languages]) {
    const known = findLanguage(code)
    if (known) return known
  }
  return 'en'
}

/** Shows the app in a language and remembers it. */
export function showLanguage(code: Language): void {
  current.value = code
  writeCookie(cookieName, code, cookieSeconds)
  document.documentElement.lang = code
  document
    .querySelector('meta[name=description]')
    ?.setAttribute('content', messages[code].app.description)
}
