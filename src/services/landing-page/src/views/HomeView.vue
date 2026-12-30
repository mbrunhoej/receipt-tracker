<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'

import { ApiError, getSettings, listReceipts, type NewReceipt, type Receipt, type Settings } from '../api'
import AddReceiptDialog from '../components/AddReceiptDialog.vue'
import AppLogo from '../components/AppLogo.vue'
import MessageBox from '../components/MessageBox.vue'
import ReceiptRow from '../components/ReceiptRow.vue'
import SettingsDialog from '../components/SettingsDialog.vue'
import { nextDeadline, receiptStatus, today, type Status } from '../deadlines'
import { clearToken, signInNotice } from '../session'

const pageSize = 25

// A receipt that ends soon is still covered, so it is in both filters.
const filters: { name: string; statuses: Status[] }[] = [
  { name: 'All', statuses: ['soon', 'active', 'expired', 'none'] },
  { name: 'Ending soon', statuses: ['soon'] },
  { name: 'Covered', statuses: ['soon', 'active'] },
  { name: 'Expired', statuses: ['expired'] },
  { name: 'No deadlines', statuses: ['none'] },
]

const router = useRouter()
const addDialog = useTemplateRef('addDialog')
const settingsDialog = useTemplateRef('settingsDialog')

const receipts = ref<Receipt[] | null>(null)
const loading = ref(false)
const error = ref('')
const settings = ref<Settings | null>(null)
const settingsError = ref('')
const savedName = ref('')
const fileError = ref('')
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
  if (sort.value === 'name') return a.name.localeCompare(b.name)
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
  error.value = ''
  try {
    const loaded = await listReceipts()
    if (current === latestLoad) receipts.value = loaded
  } catch (cause) {
    if (current !== latestLoad) return
    if (cause instanceof ApiError && cause.status === 401) sessionEnded()
    else error.value = (cause as Error).message
  } finally {
    if (current === latestLoad) loading.value = false
  }
}

async function loadSettings(): Promise<void> {
  settingsError.value = ''
  try {
    const loaded = await getSettings()
    if (!unmounted) settings.value = loaded
  } catch (cause) {
    if (unmounted) return
    if (cause instanceof ApiError && cause.status === 401) sessionEnded()
    else settingsError.value = (cause as Error).message
  }
}

function saved(name: string, problem: string): void {
  savedName.value = name
  fileError.value = problem && `${problem} Edit the receipt to try again.`
  load()
}

// Saving an edit replaces all values, so editing again must not start from the old ones, even when
// loading the list is slow or fails.
function updated(id: number, values: NewReceipt, problem: string): void {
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

function created(name: string, problem: string): void {
  // The new receipt might not match them.
  search.value = ''
  filter.value = filters[0]!
  saved(name, problem)
}

function sessionEnded(): void {
  signInNotice.value = 'Your session has ended. Sign in again.'
  signOut()
}

function signOut(): void {
  clearToken()
  router.push('/login')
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
    <header class="flex items-center justify-between py-4">
      <AppLogo />
      <div class="-mr-3 flex">
        <button
          type="button"
          class="button-quiet"
          :disabled="!settings"
          @click="settingsDialog?.open()"
        >
          Settings
        </button>
        <button type="button" class="button-quiet" @click="signOut">Sign out</button>
      </div>
    </header>

    <main class="pt-4 sm:pt-8">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <h1 class="text-3xl font-bold tracking-tight sm:text-4xl">Receipts</h1>
        <button type="button" class="button-primary" @click="addDialog?.open()">Add receipt</button>
      </div>

      <MessageBox v-if="savedName" tone="success" class="mt-5">Saved “{{ savedName }}”.</MessageBox>
      <MessageBox v-if="fileError" tone="error" class="mt-5">{{ fileError }}</MessageBox>
      <MessageBox v-if="error" tone="error" class="mt-5">
        Your receipts could not be loaded. {{ error }}
        <button type="button" class="ml-1 font-bold underline" @click="load">Try again</button>
      </MessageBox>

      <MessageBox v-if="settingsError" tone="error" class="mt-5">
        Your settings could not be loaded, so deadlines are not filled in. {{ settingsError }}
        <button type="button" class="ml-1 font-bold underline" @click="loadSettings">Try again</button>
      </MessageBox>

      <div v-if="receipts?.length" class="mt-6 grid gap-3">
        <div class="flex flex-col gap-3 sm:flex-row">
          <input
            v-model="search"
            type="search"
            class="input sm:flex-1"
            aria-label="Search receipts"
            placeholder="Search by name or shop"
          />
          <select v-model="sort" class="input sm:w-52" aria-label="Sort receipts">
            <option value="newest">Newest first</option>
            <option value="deadline">Next deadline first</option>
            <option value="name">Name A to Z</option>
          </select>
        </div>
        <div class="flex flex-wrap gap-1.5" role="group" aria-label="Filter receipts">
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
            {{ option.name }}
            <span class="ml-1 font-mono font-normal">{{ filterCounts[index] }}</span>
          </button>
        </div>
      </div>

      <div v-if="receipts || loading" class="sheet-shadow mt-5">
        <div class="sheet" :aria-busy="loading">
          <div v-if="!receipts" role="status" class="px-5 py-6 sm:px-7">
            <span class="sr-only">Loading your receipts…</span>
            <div v-for="row in 3" :key="row" class="animate-pulse py-4" aria-hidden="true">
              <div class="h-5 w-2/5 rounded bg-line" />
              <div class="mt-3 h-4 w-1/4 rounded bg-line" />
            </div>
          </div>

          <div v-else-if="!receipts.length" class="px-6 py-16 text-center">
            <h2 class="text-xl font-bold tracking-tight">No receipts yet</h2>
            <p class="mx-auto mt-2 max-w-sm text-muted">
              Add something you bought, and see here how long you can complain about it or claim the
              warranty.
            </p>
            <button type="button" class="button-primary mt-6" @click="addDialog?.open()">
              Add your first receipt
            </button>
          </div>

          <div v-else-if="!matches.length" class="px-6 py-14 text-center">
            <h2 class="text-lg font-semibold">No receipts match</h2>
            <button
              type="button"
              class="link mt-2"
              @click="((search = ''), (filter = filters[0]!))"
            >
              Show all receipts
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
                Show more ({{ matches.length - visibleCount }} left)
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
