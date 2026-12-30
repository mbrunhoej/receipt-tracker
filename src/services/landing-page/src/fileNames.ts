/** Splits off a known extension, which stays as it is so that the file still opens after saving. */
export function splitName(name: string): { stem: string; extension: string } {
  const [, stem = name, extension = ''] =
    /^(.+)(\.(?:jpe?g|png|gif|webp|hei[cf]|pdf))$/is.exec(name) ?? []
  return { stem, extension }
}

/** Returns the new name of a file, or null if it keeps the one it has. */
export function changedName(name: string, typed: string | undefined): string | null {
  const { stem, extension } = splitName(name)
  if (typed === undefined || typed === stem) return null
  const trimmed = typed.trim()
  // The user may have typed the extension too.
  const complete = splitName(trimmed).extension.toLowerCase() === extension.toLowerCase()
  return complete ? trimmed : trimmed + extension
}
