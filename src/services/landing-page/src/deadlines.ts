import { computed } from 'vue'

import type { Receipt } from './api'
import { t } from './i18n'

/** soon: still valid, but for at most soonDays more. none: no date was given. */
export type Status = 'soon' | 'active' | 'expired' | 'none'

export interface Deadline {
  status: Status
  /** Days left. 0 on the last valid day, negative once expired. */
  days: number
  text: string
  /** The share of the period that is left, from 0 to 1. Null when the start is not known. */
  remaining: number | null
}

export const soonDays = 30

const msPerDay = 86_400_000

/**
 * The calendar date of an API value such as 2026-03-01T00:00:00+00:00. Reading it as a moment in
 * time instead would show the day before to users west of UTC.
 */
export function dateOnly(value: string | null): string {
  return value?.slice(0, 10) ?? ''
}

/** Today for the user, as YYYY-MM-DD. */
export function today(): string {
  const now = new Date()
  return toDateString(new Date(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())))
}

export function daysBetween(from: string, to: string): number {
  return Math.round((Date.parse(to) - Date.parse(from)) / msPerDay)
}

/** Adds months to a YYYY-MM-DD date. 31 January plus one month is the last day of February. */
export function addMonths(date: string, months: number): string {
  const result = new Date(date)
  const day = result.getUTCDate()
  result.setUTCMonth(result.getUTCMonth() + months)
  if (result.getUTCDate() !== day) result.setUTCDate(0)
  return toDateString(result)
}

const dateFormat = computed(
  () =>
    new Intl.DateTimeFormat(t.value.locale, {
      day: 'numeric',
      month: 'short',
      year: 'numeric',
      timeZone: 'UTC',
    }),
)

export function formatDate(date: string): string {
  return date ? dateFormat.value.format(new Date(date)) : ''
}

export function deadline(expiry: string | null, purchase: string | null, now: string): Deadline {
  const end = dateOnly(expiry)
  if (!end) return { status: 'none', days: 0, text: t.value.deadline.none, remaining: null }

  const days = daysBetween(now, end)
  const start = dateOnly(purchase)
  const period = start ? daysBetween(start, end) : 0
  return {
    status: days < 0 ? 'expired' : days <= soonDays ? 'soon' : 'active',
    days,
    text: describe(days),
    remaining: period > 0 ? Math.min(1, Math.max(0, days / period)) : null,
  }
}

function describe(days: number): string {
  const texts = t.value.deadline
  if (days < 0) return texts.expired
  if (days === 0) return texts.today
  if (days < 61) return texts.days(days)
  // Two days of slack, so that exactly two years counts as 24 months whatever the leap years.
  const months = Math.floor((days + 2) / 30.4375)
  if (months < 24) return texts.months(months)
  return texts.years(Math.floor(months / 12), months % 12)
}

/** Sums up both deadlines: what runs out soon comes first, then whatever is still valid. */
export function receiptStatus(receipt: Receipt, now: string): Status {
  const statuses = [receipt.rightOfComplaintExpiration, receipt.warrantyExpiration].map(
    (expiry) => deadline(expiry, null, now).status,
  )
  const order: Status[] = ['soon', 'active', 'expired']
  return order.find((status) => statuses.includes(status)) ?? 'none'
}

/** The first deadline that has not passed, or '' when there is none. */
export function nextDeadline(receipt: Receipt, now: string): string {
  return (
    [receipt.rightOfComplaintExpiration, receipt.warrantyExpiration]
      .map(dateOnly)
      .filter((date) => date >= now)
      .sort()[0] ?? ''
  )
}

function toDateString(date: Date): string {
  return date.toISOString().slice(0, 10)
}
