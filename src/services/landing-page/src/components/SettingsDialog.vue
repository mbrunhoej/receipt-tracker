<script setup lang="ts">
import { reactive, ref, useTemplateRef } from 'vue'

import { ApiError, errorText, saveSettings, type Settings } from '../api'
import { t, type Text } from '../i18n'
import MessageBox from './MessageBox.vue'
import TextField from './TextField.vue'

const props = defineProps<{ settings: Settings }>()
const emit = defineEmits<{ saved: [settings: Settings]; unauthenticated: [] }>()

// config-store has the same limit.
const maxMonths = 1200

const dialog = useTemplateRef('dialog')
const months = reactive({ rightOfComplaintMonths: '', warrantyMonths: '' })
const errors = ref<Partial<Record<keyof Settings | 'form', Text>>>({})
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
      errors.value[field] = (t) => t.settings.invalidMonths(maxMonths)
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
    else errors.value.form = errorText(cause)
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
        <h2 id="settings-heading" class="text-xl font-bold tracking-tight">{{ t.settings.heading }}</h2>
        <p class="mt-1.5 text-muted">{{ t.settings.intro }}</p>
      </div>
      <MessageBox v-if="errors.form" tone="error">{{ errors.form(t) }}</MessageBox>
      <div class="grid gap-5 sm:grid-cols-2">
        <TextField
          v-model="months.rightOfComplaintMonths"
          :label="t.settings.rightOfComplaintMonths"
          name="rightOfComplaintMonths"
          inputmode="numeric"
          maxlength="4"
          autocomplete="off"
          :hint="t.settings.zeroHint"
          :error="errors.rightOfComplaintMonths?.(t)"
        />
        <TextField
          v-model="months.warrantyMonths"
          :label="t.settings.warrantyMonths"
          name="warrantyMonths"
          inputmode="numeric"
          maxlength="4"
          autocomplete="off"
          :hint="t.settings.zeroHint"
          :error="errors.warrantyMonths?.(t)"
        />
      </div>
      <div class="flex justify-end gap-2">
        <button type="button" class="button-quiet" :disabled="busy" @click="dialog?.close()">
          {{ t.common.cancel }}
        </button>
        <button class="button-primary" :disabled="busy">
          {{ busy ? t.common.saving : t.settings.save }}
        </button>
      </div>
    </form>
  </dialog>
</template>
