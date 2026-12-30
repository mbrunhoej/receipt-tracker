export function readCookie(name: string): string {
  const cookie = document.cookie.split('; ').find((entry) => entry.startsWith(`${name}=`))
  return cookie?.slice(name.length + 1) ?? ''
}

/** Without maxAge, in seconds, the cookie lasts until the browser closes. 0 deletes it. */
export function writeCookie(name: string, value: string, maxAge?: number): void {
  const age = maxAge === undefined ? '' : `; max-age=${maxAge}`
  const secure = location.protocol === 'https:' ? '; secure' : ''
  document.cookie = `${name}=${value}${age}; path=/; samesite=strict${secure}`
}
