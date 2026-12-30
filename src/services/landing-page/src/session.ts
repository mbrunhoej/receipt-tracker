import { ref } from 'vue'

const cookieName = 'token'

// Shown once on the sign-in page, for example after registering.
export const signInNotice = ref('')
export const signInUsername = ref('')

export function getToken(): string {
  const cookie = document.cookie.split('; ').find((entry) => entry.startsWith(`${cookieName}=`))
  return cookie?.slice(cookieName.length + 1) ?? ''
}

export function hasToken(): boolean {
  return getToken() !== ''
}

export function saveToken(token: string): void {
  document.cookie = `${cookieName}=${token}; ${cookieAttributes()}`
}

export function clearToken(): void {
  document.cookie = `${cookieName}=; max-age=0; ${cookieAttributes()}`
}

function cookieAttributes(): string {
  const secure = location.protocol === 'https:' ? '; secure' : ''
  return `path=/; samesite=strict${secure}`
}
