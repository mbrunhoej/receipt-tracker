import type { Messages, Text } from './i18n'
import { en } from './i18n/en'
import { getToken } from './session'

/** A file attached to a receipt. The id is the one file-vault knows it by. */
export interface ReceiptFile {
  id: number
  name: string
  type: string
  size: number
}

/** A file the user has chosen but not uploaded. Its id is negative, unlike that of any stored file. */
export interface NewFile {
  id: number
  name: string
  content: File
}

export interface Receipt {
  id: number
  name: string
  shop: string | null
  purchaseDate: string | null
  rightOfComplaintExpiration: string | null
  warrantyExpiration: string | null
  files: ReceiptFile[]
}

export interface NewReceipt {
  name: string
  boughtAt: string
  purchaseDate: string
  rightOfComplaintExpiration: string
  warrantyExpiration: string
}

/** How long after the purchase each deadline of a new receipt ends. 0 leaves the date blank. */
export interface Settings {
  rightOfComplaintMonths: number
  warrantyMonths: number
}

/** What the file picker offers. On a phone this includes taking a photo. */
export const acceptedFiles = 'image/*,application/pdf'

// file-vault accepts 50 MiB for the whole request, so this leaves room for what surrounds the file.
const maxFileBytes = 50 * 1024 * 1024 - 4096

/** The longest file name the services accept when renaming. */
export const maxFileNameLength = 255

/** A failed request, with a text that can be shown to the user. */
export class ApiError extends Error {
  readonly text: Text
  readonly status: number

  constructor(text: Text, status = 0) {
    super(text(en))
    this.text = text
    this.status = status
  }
}

/** What to tell the user about anything that was thrown. */
export function errorText(cause: unknown): Text {
  return cause instanceof ApiError ? cause.text : (t) => t.errors.unknown
}

export async function signIn(username: string, password: string): Promise<string> {
  try {
    const data = await post('/api/authorization-server/token', { username, password })
    return data.access_token
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      throw new ApiError((t) => t.login.wrongCredentials, 401)
    }
    throw error
  }
}

/**
 * Makes the server forget the token. The user is signed out here in any case, so nothing waits for it
 * and a failure is ignored: the token then ends by itself.
 */
export function endSession(token: string): void {
  send('/api/authorization-server/logout', {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}` },
    keepalive: true,
  }).catch(() => {})
}

export async function register(username: string, password: string): Promise<void> {
  await post('/api/user-manager/user', { username, password })
}

/** Returns every receipt of the signed-in user, oldest first. */
export async function listReceipts(): Promise<Receipt[]> {
  return (await request('/api/receipt-manager/receipts', { headers: authorization() })).receipts
}

/** Returns the id of the new receipt. */
export async function createReceipt(receipt: NewReceipt): Promise<number> {
  return (await post('/api/receipt-manager/receipt', { ...receipt }, authorization())).id
}

/** Returns the user's settings, or the system's if they have not saved any. */
export function getSettings(): Promise<Settings> {
  return request('/api/config-store/settings', { headers: authorization() })
}

export function saveSettings(settings: Settings): Promise<Settings> {
  const body = new URLSearchParams({
    rightOfComplaintMonths: String(settings.rightOfComplaintMonths),
    warrantyMonths: String(settings.warrantyMonths),
  })
  return request('/api/config-store/settings', { method: 'PUT', headers: authorization(), body })
}

/** Replaces all values of a receipt. A blank one is cleared. */
export async function updateReceipt(id: number, receipt: NewReceipt): Promise<void> {
  await request(`/api/receipt-manager/receipt/${id}`, {
    method: 'PUT',
    headers: authorization(),
    body: new URLSearchParams({ ...receipt }),
  })
}

/** Uploads a file under the given name and attaches it to a receipt. */
export async function attachFile(receiptId: number, file: File, name: string): Promise<void> {
  const problem = fileProblem(file)
  if (problem) throw new ApiError(problem)
  const body = new FormData()
  body.append('file_obj', file)
  const url = `/api/file-vault/file?${new URLSearchParams({ name })}`
  const { id } = await request(url, { method: 'POST', headers: authorization(), body })
  const attachUrl = `/api/receipt-manager/receipt/${receiptId}/files`
  await post(attachUrl, { file_id: String(id) }, authorization())
}

/** Renames a file attached to a receipt. */
export async function renameFile(receiptId: number, fileId: number, name: string): Promise<void> {
  await request(`/api/receipt-manager/receipt/${receiptId}/files/${fileId}`, {
    method: 'PATCH',
    headers: authorization(),
    body: new URLSearchParams({ name }),
  })
}

/** Takes a file off a receipt and deletes it. */
export async function removeFile(receiptId: number, fileId: number): Promise<void> {
  const url = `/api/receipt-manager/receipt/${receiptId}/files/${fileId}`
  try {
    await request(url, { method: 'DELETE', headers: authorization() })
  } catch (error) {
    // It is already gone, for example because it was removed in another tab.
    if (!(error instanceof ApiError && error.status === 404)) throw error
  }
}

/** Says why a file cannot be uploaded, or returns null. file-vault also checks the content. */
export function fileProblem(file: File): Text | null {
  if (file.size === 0) return (t) => t.files.empty
  return file.size > maxFileBytes ? (t) => t.files.tooLarge : null
}

export async function downloadFile(file: ReceiptFile): Promise<Blob> {
  const response = await send(`/api/file-vault/file?id=${file.id}`, { headers: authorization() })
  if (response.status === 404) throw new ApiError((t) => t.errors.fileNotFound, 404)
  if (!response.ok) throw await failure(response)
  try {
    // file-vault sends every file as unknown bytes. The type it found is in the receipt.
    return new Blob([await response.arrayBuffer()], { type: file.type })
  } catch {
    throw new ApiError((t) => t.errors.downloadInterrupted)
  }
}

function authorization(): Record<string, string> {
  return { Authorization: `Bearer ${getToken()}` }
}

function post(url: string, form: Record<string, string>, headers = {}): Promise<any> {
  return request(url, { method: 'POST', headers, body: new URLSearchParams(form) })
}

async function request(url: string, options: RequestInit): Promise<any> {
  const response = await send(url, options)
  if (!response.ok) throw await failure(response)
  const body = await response.json().catch(() => null)
  if (body === null) throw new ApiError((t) => t.errors.unexpectedAnswer)
  return body
}

async function send(url: string, options: RequestInit): Promise<Response> {
  try {
    return await fetch(url, options)
  } catch {
    throw new ApiError((t) => t.errors.unreachable)
  }
}

async function failure(response: Response): Promise<ApiError> {
  const body = await response.json().catch(() => null)
  return new ApiError(failureText(response.status, body), response.status)
}

function failureText(status: number, body: any): Text {
  // The services explain a rejected value in "error" or "message". Some put the status in front.
  const reason = body?.error ?? body?.message
  if (status >= 500 || typeof reason !== 'string') return (t) => t.errors.server
  const known = reason.replace(/^\d{3}: /, '')
  return (t) => (isKnownReason(known) ? t.serverReasons[known] : t.errors.rejected(known))
}

function isKnownReason(reason: string): reason is keyof Messages['serverReasons'] {
  return Object.hasOwn(en.serverReasons, reason)
}
