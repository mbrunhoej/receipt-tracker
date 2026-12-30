<script setup lang="ts">
import { reactive, ref, useTemplateRef, watch } from 'vue'

import {
  ApiError,
  attachFile,
  createReceipt,
  removeFile,
  renameFile,
  updateReceipt,
  type NewFile,
  type NewReceipt,
  type Receipt,
  type Settings,
} from '../api'
import { addMonths, dateOnly, today } from '../deadlines'
import { changedName } from '../fileNames'
import DateField from './DateField.vue'
import FileField from './FileField.vue'
import FileRow from './FileRow.vue'
import MessageBox from './MessageBox.vue'
import TextField from './TextField.vue'

// Without settings the deadlines are not filled in.
const props = defineProps<{ settings: Settings | null }>()
const emit = defineEmits<{
  created: [name: string, problem: string]
  updated: [id: number, values: NewReceipt, problem: string]
  unauthenticated: []
}>()

const emptyReceipt: NewReceipt = {
  name: '',
  boughtAt: '',
  purchaseDate: '',
  rightOfComplaintExpiration: '',
  warrantyExpiration: '',
}

const dialog = useTemplateRef('dialog')
const receipt = reactive({ ...emptyReceipt })
const errors = ref<Partial<Record<keyof NewReceipt | 'form' | `file-${number}`, string>>>({})
/** The files to attach on saving. */
const files = ref<NewFile[]>([])
/** The receipt being edited, or null when adding one. */
const original = ref<Receipt | null>(null)
/** The ids of the attached files to delete on saving. */
const removals = ref<number[]>([])
/** What the user typed to rename files, attached or not, by id and without the extension. */
const newNames = ref<Record<number, string>>({})
const busy = ref(false)
// A new key makes new inputs, because a half-typed date stays in the input when its value is reset.
const formKey = ref(0)

// The dates that were filled in. A deadline that differs from its date here was changed by the user,
// or cleared, and is left alone.
const filledIn = { rightOfComplaintExpiration: '', warrantyExpiration: '' }

watch(() => [receipt.purchaseDate, props.settings], fillInDeadlines)

function fillInDeadlines(): void {
  fillIn('rightOfComplaintExpiration', receipt.purchaseDate, props.settings?.rightOfComplaintMonths)
  fillIn('warrantyExpiration', receipt.purchaseDate, props.settings?.warrantyMonths)
}

function fillIn(field: keyof typeof filledIn, purchase: string, months = 0): void {
  // The dates of a stored receipt are never changed for the user, not even blank ones.
  if (original.value || receipt[field] !== filledIn[field]) return
  const date = purchase && months ? addMonths(purchase, months) : ''
  // A year above 9999 has more digits, and a date input cannot hold it.
  filledIn[field] = date.length === 10 ? date : ''
  receipt[field] = filledIn[field]
}

/** Opens the form to edit the given receipt, or to add one. */
function open(existing: Receipt | null = null): void {
  original.value = existing
  removals.value = []
  newNames.value = {}
  Object.assign(filledIn, { rightOfComplaintExpiration: '', warrantyExpiration: '' })
  Object.assign(receipt, existing ? formValues(existing) : { ...emptyReceipt, purchaseDate: today() })
  // The watcher does not run when the form last held the same purchase date.
  fillInDeadlines()
  files.value = []
  errors.value = {}
  formKey.value++
  dialog.value?.showModal()
}

function formValues(existing: Receipt): NewReceipt {
  return {
    name: existing.name,
    boughtAt: existing.shop ?? '',
    purchaseDate: dateOnly(existing.purchaseDate),
    rightOfComplaintExpiration: dateOnly(existing.rightOfComplaintExpiration),
    warrantyExpiration: dateOnly(existing.warrantyExpiration),
  }
}

function toggleRemoval(id: number): void {
  removals.value = removals.value.includes(id)
    ? removals.value.filter((other) => other !== id)
    : [...removals.value, id]
}

/** Undefined means that the file keeps its name. */
function rename(id: number, name: string | undefined): void {
  delete errors.value[`file-${id}`]
  if (name === undefined) delete newNames.value[id]
  else newNames.value[id] = name
}

function validate(form: HTMLFormElement): boolean {
  errors.value = {}
  if (!receipt.name.trim()) errors.value.name = 'Give the receipt a name.'
  // The value of a half-typed date is blank, so without this it would be saved as not set.
  for (const input of form.querySelectorAll<HTMLInputElement>('input[type=date]')) {
    if (!input.validity.valid) {
      errors.value[input.name as keyof NewReceipt] = 'Enter a complete date, or clear it.'
    }
  }
  const attached = original.value?.files.filter((file) => !removals.value.includes(file.id)) ?? []
  for (const file of [...attached, ...files.value]) {
    if (newNames.value[file.id]?.trim() === '') {
      errors.value[`file-${file.id}`] = 'Give the file a name.'
    }
  }
  const [firstInvalid] = Object.keys(errors.value)
  if (!firstInvalid) return true
  form.querySelector<HTMLInputElement>(`[name=${firstInvalid}]`)?.focus()
  return false
}

async function submit(event: Event): Promise<void> {
  if (busy.value || !validate(event.currentTarget as HTMLFormElement)) return
  busy.value = true
  try {
    const name = receipt.name.trim()
    const values = { ...receipt, name, boughtAt: receipt.boughtAt.trim() }
    const existing = original.value
    if (existing) await updateReceipt(existing.id, values)
    const id = existing ? existing.id : await createReceipt(values)
    const problem = await saveFiles(id)
    dialog.value?.close()
    if (existing) emit('updated', id, values, problem)
    else emit('created', name, problem)
  } catch (cause) {
    if (cause instanceof ApiError && cause.status === 401) emit('unauthenticated')
    else errors.value.form = (cause as Error).message
  } finally {
    busy.value = false
  }
}

// The receipt is saved by now, so a file that fails must not keep the form open: saving again would
// make a second receipt, or attach the other files twice. Editing the receipt can put it right.
async function saveFiles(receiptId: number): Promise<string> {
  const problems: string[] = []
  async function attempt(name: string, failed: string, action: Promise<void>): Promise<void> {
    try {
      await action
    } catch (cause) {
      if (cause instanceof ApiError && cause.status === 401) throw cause
      problems.push(`“${name}” could not be ${failed}. ${(cause as Error).message}`)
    }
  }
  for (const file of original.value?.files ?? []) {
    if (removals.value.includes(file.id)) {
      await attempt(file.name, 'deleted', removeFile(receiptId, file.id))
      continue
    }
    const name = changedName(file.name, newNames.value[file.id])
    if (name !== null) {
      await attempt(file.name, 'renamed', renameFile(receiptId, file.id, name))
    }
  }
  for (const file of files.value) {
    const name = changedName(file.name, newNames.value[file.id]) ?? file.name
    await attempt(name, 'attached', attachFile(receiptId, file.content, name))
  }
  return problems.join(' ')
}

// Closing while saving would hide whether it worked.
function cancel(event: Event): void {
  if (busy.value) event.preventDefault()
}

defineExpose({ open })
</script>

<template>
  <dialog
    ref="dialog"
    aria-labelledby="receipt-dialog-heading"
    class="mx-auto mt-auto mb-0 max-h-[94dvh] w-full max-w-none overflow-y-auto rounded-t-2xl bg-paper p-0 text-ink shadow-2xl backdrop:bg-black/50 sm:my-auto sm:max-w-lg sm:rounded-2xl"
    @cancel="cancel"
  >
    <form
      :key="formKey"
      class="grid gap-5 p-5 sm:p-7"
      novalidate
      @submit.prevent="submit"
    >
      <h2 id="receipt-dialog-heading" class="text-xl font-bold tracking-tight">
        {{ original ? 'Edit receipt' : 'Add a receipt' }}
      </h2>
      <MessageBox v-if="errors.form" tone="error">{{ errors.form }}</MessageBox>
      <TextField
        v-model="receipt.name"
        label="What did you buy?"
        name="name"
        maxlength="60"
        autofocus
        autocomplete="off"
        :error="errors.name"
      />
      <div class="grid gap-5 sm:grid-cols-2">
        <TextField
          v-model="receipt.boughtAt"
          label="Shop"
          name="boughtAt"
          maxlength="100"
          autocomplete="off"
        />
        <TextField
          v-model="receipt.purchaseDate"
          label="Purchase date"
          name="purchaseDate"
          type="date"
          max="9999-12-31"
          :error="errors.purchaseDate"
        />
      </div>
      <div class="grid gap-5 border-t border-dashed border-edge pt-5 sm:grid-cols-2">
        <DateField
          v-model="receipt.rightOfComplaintExpiration"
          label="Right of complaint until"
          name="rightOfComplaintExpiration"
          :purchase="receipt.purchaseDate"
          :error="errors.rightOfComplaintExpiration"
        />
        <DateField
          v-model="receipt.warrantyExpiration"
          label="Warranty until"
          name="warrantyExpiration"
          :purchase="receipt.purchaseDate"
          :error="errors.warrantyExpiration"
        />
      </div>
      <div class="grid gap-5 border-t border-dashed border-edge pt-5">
        <div v-if="original?.files.length">
          <h3 class="mb-1.5 text-sm font-semibold">Attached files</h3>
          <ul class="grid gap-1">
            <FileRow
              v-for="file in original.files"
              :key="file.id"
              :file="file"
              :new-name="newNames[file.id]"
              :removed="removals.includes(file.id)"
              :disabled="busy"
              :error="errors[`file-${file.id}`]"
              @update:new-name="rename(file.id, $event)"
            >
              <button
                type="button"
                class="button-quiet text-sm"
                :disabled="busy"
                @click="toggleRemoval(file.id)"
              >
                {{ removals.includes(file.id) ? 'Keep' : 'Delete' }}
                <span class="sr-only">{{ file.name }}</span>
              </button>
            </FileRow>
          </ul>
        </div>
        <FileField
          v-model="files"
          :label="original ? 'Add a photo or PDF' : 'Photo or PDF of the receipt'"
          :disabled="busy"
          :new-names="newNames"
          :errors="errors"
          @rename="rename"
        />
      </div>
      <div class="flex justify-end gap-2">
        <button type="button" class="button-quiet" :disabled="busy" @click="dialog?.close()">
          Cancel
        </button>
        <button class="button-primary" :disabled="busy">
          {{ busy ? 'Saving…' : original ? 'Save changes' : 'Save receipt' }}
        </button>
      </div>
    </form>
  </dialog>
</template>
