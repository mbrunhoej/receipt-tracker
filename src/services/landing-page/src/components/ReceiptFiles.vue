<script setup lang="ts">
import { nextTick, onUnmounted, ref, useTemplateRef } from 'vue'

import { ApiError, downloadFile, errorText, type ReceiptFile } from '../api'
import { t, type Text } from '../i18n'
import MessageBox from './MessageBox.vue'

defineProps<{ files: ReceiptFile[] }>()
const emit = defineEmits<{ unauthenticated: [] }>()

const dialog = useTemplateRef('dialog')
const busy = ref(false)
const error = ref<Text | null>(null)
const picture = ref<{ name: string; url: string; broken: boolean } | null>(null)
let unmounted = false

/** Shows a picture in the page and saves anything else, so that a file never runs as a page. */
async function open(file: ReceiptFile): Promise<void> {
  if (busy.value) return
  busy.value = true
  error.value = null
  try {
    const url = URL.createObjectURL(await downloadFile(file))
    if (unmounted) {
      URL.revokeObjectURL(url)
    } else if (file.type.startsWith('image/')) {
      picture.value = { name: file.name, url, broken: false }
      await nextTick()
      dialog.value?.showModal()
    } else {
      save(file.name, url)
      // The browser needs the address until it has started saving.
      setTimeout(() => URL.revokeObjectURL(url), 60_000)
    }
  } catch (cause) {
    if (signedOut(cause)) return
    const reason = errorText(cause)
    error.value = (t) => t.files.notOpened(file.name, reason(t))
  } finally {
    busy.value = false
  }
}

function save(name: string, url: string): void {
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
}

function signedOut(cause: unknown): boolean {
  const ended = cause instanceof ApiError && cause.status === 401
  // Whoever has signed in since must not be signed out by a late answer.
  if (ended && !unmounted) emit('unauthenticated')
  return ended
}

function forgetPicture(): void {
  if (picture.value) URL.revokeObjectURL(picture.value.url)
  picture.value = null
}

onUnmounted(() => {
  unmounted = true
  forgetPicture()
})
</script>

<template>
  <div>
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
      <button
        v-for="file in files"
        :key="file.id"
        type="button"
        class="link min-h-10 text-left wrap-anywhere disabled:opacity-60"
        :disabled="busy"
        @click="open(file)"
      >
        <span class="sr-only">{{ file.type.startsWith('image/') ? t.files.show : t.common.download }}</span>
        {{ file.name }}
      </button>
      <span v-if="busy" role="status" class="text-muted">{{ t.files.opening }}</span>
    </div>
    <MessageBox v-if="error" tone="error" class="mt-2">{{ error(t) }}</MessageBox>

    <dialog
      v-if="picture"
      ref="dialog"
      :aria-label="picture.name"
      class="m-auto max-h-[94dvh] max-w-[94vw] overflow-y-auto rounded-2xl bg-paper p-4 text-ink shadow-2xl backdrop:bg-black/50"
      @close="forgetPicture"
    >
      <p v-if="picture.broken" class="px-2 py-8">
        {{ t.files.pictureNotShown }}
      </p>
      <img
        v-else
        :src="picture.url"
        :alt="picture.name"
        class="mx-auto max-h-[75dvh] max-w-full rounded-lg"
        @error="picture.broken = true"
      />
      <div class="mt-3 flex justify-end gap-2">
        <button type="button" class="button-quiet" @click="save(picture.name, picture.url)">
          {{ t.common.download }}
        </button>
        <button type="button" class="button-primary" @click="dialog?.close()">
          {{ t.files.close }}
        </button>
      </div>
    </dialog>
  </div>
</template>
