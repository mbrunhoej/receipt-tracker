<script setup lang="ts">
import { reactive, ref, useTemplateRef } from 'vue'

import { ApiError, saveSettings, type Settings } from '../api'
import MessageBox from './MessageBox.vue'
import TextField from './TextField.vue'

const props = defineProps<{ settings: Settings }>()
const emit = defineEmits<{ saved: [settings: Settings]; unauthenticated: [] }>()

// config-store has the same limit.
const maxMonths = 1200

const dialog = useTemplateRef('dialog')
const months = reactive({ rightOfComplaintMonths: '', warrantyMonths: '' })
const errors = ref<Partial<Record<keyof Settings | 'form', string>>>({})
const busy = ref(false)

function open(): void {
  months.rightOfComplaintMonths = String(props.settings.rightOfComplaintMonths)
  months.warrantyMonths = String(props.settings.warrantyMonths)
  errors.value = {}
  dialog.value?.showModal()
}

async function submit(event: Event): Promise<void> {
  if (busy.value) return
  errors.value = {}
  for (const field of ['rightOfComplaintMonths', 'warrantyMonths'] as const) {
    const text = months[field].trim()
    if (!/^\d+$/.test(text) || Number(text) > maxMonths) {
      errors.value[field] = `Enter a whole number from 0 to ${maxMonths}.`
    }
  }
  const [firstInvalid] = Object.keys(errors.value)
  if (firstInvalid) {
    const form = event.currentTarget as HTMLFormElement
    form.querySelector<HTMLInputElement>(`[name=${firstInvalid}]`)?.focus()
    return
  }
  busy.value = true
  try {
    const saved = await saveSettings({
      rightOfComplaintMonths: Number(months.rightOfComplaintMonths),
      warrantyMonths: Number(months.warrantyMonths),
    })
    dialog.value?.close()
    emit('saved', saved)
  } catch (cause) {
    if (cause instanceof ApiError && cause.status === 401) emit('unauthenticated')
    else errors.value.form = (cause as Error).message
  } finally {
    busy.value = false
  }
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
    aria-labelledby="settings-heading"
    class="mx-auto mt-auto mb-0 max-h-[94dvh] w-full max-w-none overflow-y-auto rounded-t-2xl bg-paper p-0 text-ink shadow-2xl backdrop:bg-black/50 sm:my-auto sm:max-w-lg sm:rounded-2xl"
    @cancel="cancel"
  >
    <form class="grid gap-5 p-5 sm:p-7" novalidate @submit.prevent="submit">
      <div>
        <h2 id="settings-heading" class="text-xl font-bold tracking-tight">Settings</h2>
        <p class="mt-1.5 text-muted">
          New receipts get these deadlines, counted from the purchase date. You can still change
          them on each receipt, and receipts you have already saved stay as they are.
        </p>
      </div>
      <MessageBox v-if="errors.form" tone="error">{{ errors.form }}</MessageBox>
      <div class="grid gap-5 sm:grid-cols-2">
        <TextField
          v-model="months.rightOfComplaintMonths"
          label="Right of complaint (months)"
          name="rightOfComplaintMonths"
          inputmode="numeric"
          maxlength="4"
          autocomplete="off"
          hint="Enter 0 to leave the date blank."
          :error="errors.rightOfComplaintMonths"
        />
        <TextField
          v-model="months.warrantyMonths"
          label="Warranty (months)"
          name="warrantyMonths"
          inputmode="numeric"
          maxlength="4"
          autocomplete="off"
          hint="Enter 0 to leave the date blank."
          :error="errors.warrantyMonths"
        />
      </div>
      <div class="flex justify-end gap-2">
        <button type="button" class="button-quiet" :disabled="busy" @click="dialog?.close()">
          Cancel
        </button>
        <button class="button-primary" :disabled="busy">
          {{ busy ? 'Saving…' : 'Save settings' }}
        </button>
      </div>
    </form>
  </dialog>
</template>
