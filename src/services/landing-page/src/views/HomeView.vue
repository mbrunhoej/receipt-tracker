<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'

import {
  ApiError,
  endSession,
  errorText,
  getSettings,
  listReceipts,
  type NewReceipt,
  type Receipt,
  type Settings,
} from '../api'
import AddReceiptDialog from '../components/AddReceiptDialog.vue'
import AppLogo from '../components/AppLogo.vue'
import LanguageSwitch from '../components/LanguageSwitch.vue'
import MessageBox from '../components/MessageBox.vue'
import ReceiptRow from '../components/ReceiptRow.vue'
import SettingsDialog from '../components/SettingsDialog.vue'
import { nextDeadline, receiptStatus, today, type Status } from '../deadlines'
import { t, type Messages, type Text } from '../i18n'
import { clearToken, getToken, signInNotice } from '../session'

const pageSize = 25

// A receipt that ends soon is still covered, so it is in both filters.
const filters: { name: keyof Messages['home']['filters']; statuses: Status[] }[] = [
  { name: 'all', statuses: ['soon', 'active', 'expired', 'none'] },
  { name: 'soon', statuses: ['soon'] },
  { name: 'covered', statuses: ['soon', 'active'] },
  { name: 'expired', statuses: ['expired'] },
  { name: 'none', statuses: ['none'] },
]

const router = useRouter()
const addDialog = useTemplateRef('addDialog')
const settingsDialog = useTemplateRef('settingsDialog')

const receipts = ref<Receipt[] | null>(null)
const loading = ref(false)
const error = ref<Text | null>(null)
const settings = ref<Settings | null>(null)
const settingsError = ref<Text | null>(null)
const savedName = ref('')
const fileError = ref<Text | null>(null)
const now = ref(today())

const search = ref('')
// Shallow, so that it stays the same object as the one in filters and can be compared with it.
const filter = shallowRef(filters[0]!)
const sort = ref<'newest' | 'deadline' | 'name'>('newest')
const visibleCount = ref(pageSize)

const found = computed(() => {
  const text = search.value.trim().toLowerCase()
  return (receipts.value ?? []).filter((receipt) =>
    [receipt.name, receipt.shop].some((value) => value?.toLowerCase().includes(text)),
  )
})

const filterCounts = computed(() => {
  const statuses = found.value.map((receipt) => receiptStatus(receipt, now.value))
  return filters.map((option) => statuses.filter((status) => option.statuses.includes(status)).length)
})

const matches = computed(() =>
  found.value
    .filter((receipt) => filter.value.statuses.includes(receiptStatus(receipt, now.value)))
    .sort(compare),
)

function compare(a: Receipt, b: Receipt): number {
  if (sort.value === 'name') return a.name.localeCompare(b.name, t.value.locale)
  if (sort.value === 'deadline') {
    // Receipts without a coming deadline go last.
    const [first, second] = [a, b].map((receipt) => nextDeadline(receipt, now.value) || '~')
    if (first !== second) return first! < second! ? -1 : 1
  }
  return b.id - a.id
}

watch([search, filter, sort], () => (visibleCount.value = pageSize))

// Only the latest request counts. A late answer must not replace a newer list, or sign out whoever
// has signed in since.
let latestLoad = 0
let unmounted = false

async function load(): Promise<void> {
  const current = ++latestLoad
  loading.value = true
  error.value = null
  try {
    const loaded = await listReceipts()
    if (current === latestLoad) receipts.value = loaded
  } catch (cause) {
    if (current !== latestLoad) return
    if (cause instanceof ApiError && cause.status === 401) sessionEnded()
    else error.value = errorText(cause)
  } finally {
    if (current === latestLoad) loading.value = false
  }
}

async function loadSettings(): Promise<void> {
  settingsError.value = null
  try {
    const loaded = await getSettings()
    if (!unmounted) settings.value = loaded
  } catch (cause) {
    if (unmounted) return
    if (cause instanceof ApiError && cause.status === 401) sessionEnded()
    else settingsError.value = errorText(cause)
  }
}

function saved(name: string, problem: Text | null): void {
  savedName.value = name
  fileError.value = problem && ((t) => `${problem(t)} ${t.home.editToRetry}`)
  load()
}

// Saving an edit replaces all values, so editing again must not start from the old ones, even when
// loading the list is slow or fails.
function updated(id: number, values: NewReceipt, problem: Text | null): void {
  const receipt = receipts.value?.find((other) => other.id === id)
  if (receipt) {
    receipt.name = values.name
    receipt.shop = values.boughtAt || null
    receipt.purchaseDate = values.purchaseDate || null
    receipt.rightOfComplaintExpiration = values.rightOfComplaintExpiration || null
    receipt.warrantyExpiration = values.warrantyExpiration || null
  }
  saved(values.name, problem)
}

function created(name: string, problem: Text | null): void {
  // The new receipt might not match them.
  search.value = ''
  filter.value = filters[0]!
  saved(name, problem)
}

function sessionEnded(): void {
  signInNotice.value = (t) => t.login.sessionEnded
  signOut()
}

function signOut(): void {
  const token = getToken()
  if (token) endSession(token)
  clearToken()
  router.push({ name: 'login' })
}

// Keeps the days left right in a tab that stays open overnight.
function updateToday(): void {
  now.value = today()
}

onMounted(() => {
  load()
  loadSettings()
  document.addEventListener('visibilitychange', updateToday)
})

onUnmounted(() => {
  unmounted = true
  latestLoad++
  document.removeEventListener('visibilitychange', updateToday)
})
</script>

<template>
  <div class="mx-auto max-w-4xl px-4 pb-16 sm:px-6">
    <header class="flex flex-wrap items-center justify-between py-4">
      <AppLogo />
      <div class="-mr-3 ml-auto flex">
        <LanguageSwitch />
        <button
          type="button"
          class="button-quiet"
          :disabled="!settings"
          @click="settingsDialog?.open()"
        >
          {{ t.home.settings }}
        </button>
        <button type="button" class="button-quiet" @click="signOut">{{ t.home.signOut }}</button>
      </div>
    </header>

    <main class="pt-4 sm:pt-8">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <h1 class="text-3xl font-bold tracking-tight sm:text-4xl">{{ t.home.heading }}</h1>
        <button type="button" class="button-primary" @click="addDialog?.open()">
          {{ t.home.addReceipt }}
        </button>
      </div>

      <MessageBox v-if="savedName" tone="success" class="mt-5">
        {{ t.home.saved(savedName) }}
      </MessageBox>
      <MessageBox v-if="fileError" tone="error" class="mt-5">{{ fileError(t) }}</MessageBox>
      <MessageBox v-if="error" tone="error" class="mt-5">
        {{ t.home.receiptsNotLoaded }} {{ error(t) }}
        <button type="button" class="ml-1 font-bold underline" @click="load">
          {{ t.common.tryAgain }}
        </button>
      </MessageBox>

      <MessageBox v-if="settingsError" tone="error" class="mt-5">
        {{ t.home.settingsNotLoaded }} {{ settingsError(t) }}
        <button type="button" class="ml-1 font-bold underline" @click="loadSettings">
          {{ t.common.tryAgain }}
        </button>
      </MessageBox>

      <div v-if="receipts?.length" class="mt-6 grid gap-3">
        <div class="flex flex-col gap-3 sm:flex-row">
          <input
            v-model="search"
            type="search"
            class="input sm:flex-1"
            :aria-label="t.home.searchLabel"
            :placeholder="t.home.searchPlaceholder"
          />
          <select v-model="sort" class="input sm:w-52" :aria-label="t.home.sortLabel">
            <option value="newest">{{ t.home.sort.newest }}</option>
            <option value="deadline">{{ t.home.sort.deadline }}</option>
            <option value="name">{{ t.home.sort.name }}</option>
          </select>
        </div>
        <div class="flex flex-wrap gap-1.5" role="group" :aria-label="t.home.filterLabel">
          <button
            v-for="(option, index) in filters"
            :key="option.name"
            type="button"
            class="min-h-10 rounded-lg px-3 text-sm font-semibold transition-colors"
            :class="
              option === filter ? 'bg-ink text-desk' : 'text-muted hover:bg-ink/8 hover:text-ink'
            "
            :aria-pressed="option === filter"
            @click="filter = option"
          >
            {{ t.home.filters[option.name] }}
            <span class="ml-1 font-mono font-normal">{{ filterCounts[index] }}</span>
          </button>
        </div>
      </div>

      <div v-if="receipts || loading" class="sheet-shadow mt-5">
        <div class="sheet" :aria-busy="loading">
          <div v-if="!receipts" role="status" class="px-5 py-6 sm:px-7">
            <span class="sr-only">{{ t.home.loading }}</span>
            <div v-for="row in 3" :key="row" class="animate-pulse py-4" aria-hidden="true">
              <div class="h-5 w-2/5 rounded bg-line" />
              <div class="mt-3 h-4 w-1/4 rounded bg-line" />
            </div>
          </div>

          <div v-else-if="!receipts.length" class="px-6 py-16 text-center">
            <h2 class="text-xl font-bold tracking-tight">{{ t.home.emptyHeading }}</h2>
            <p class="mx-auto mt-2 max-w-sm text-muted">
              {{ t.home.emptyText }}
            </p>
            <button type="button" class="button-primary mt-6" @click="addDialog?.open()">
              {{ t.home.addFirst }}
            </button>
          </div>

          <div v-else-if="!matches.length" class="px-6 py-14 text-center">
            <h2 class="text-lg font-semibold">{{ t.home.noMatches }}</h2>
            <button
              type="button"
              class="link mt-2"
              @click="((search = ''), (filter = filters[0]!))"
            >
              {{ t.home.showAll }}
            </button>
          </div>

          <template v-else>
            <ul class="[&>li:first-child]:border-t-0">
              <ReceiptRow
                v-for="receipt in matches.slice(0, visibleCount)"
                :key="receipt.id"
                :receipt="receipt"
                :now="now"
                @edit="addDialog?.open(receipt)"
                @unauthenticated="sessionEnded"
              />
            </ul>
            <div
              v-if="matches.length > visibleCount"
              class="border-t border-dashed border-line px-5 pt-4 pb-2 text-center"
            >
              <button type="button" class="button-quiet" @click="visibleCount += pageSize">
                {{ t.home.showMore(matches.length - visibleCount) }}
              </button>
            </div>
          </template>
        </div>
      </div>
    </main>

    <AddReceiptDialog
      ref="addDialog"
      :settings="settings"
      @created="created"
      @updated="updated"
      @unauthenticated="sessionEnded"
    />
    <SettingsDialog
      v-if="settings"
      ref="settingsDialog"
      :settings="settings"
      @saved="settings = $event"
      @unauthenticated="sessionEnded"
    />
  </div>
</template>
