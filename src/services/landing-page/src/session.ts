import { ref } from 'vue'

import { readCookie, writeCookie } from './cookies'
import type { Text } from './i18n'

const cookieName = 'token'

// Shown once on the sign-in page, for example after registering.
export const signInNotice = ref<Text | null>(null)
export const signInUsername = ref('')

export function getToken(): string {
  return readCookie(cookieName)
}

export function hasToken(): boolean {
  return getToken() !== ''
}

export function saveToken(token: string): void {
  writeCookie(cookieName, token)
}

export function clearToken(): void {
  writeCookie(cookieName, '', 0)
}
