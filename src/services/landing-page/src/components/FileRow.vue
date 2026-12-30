<script setup lang="ts">
import { computed, nextTick, useTemplateRef } from 'vue'

import { maxFileNameLength } from '../api'
import { splitName } from '../fileNames'
import TextField from './TextField.vue'

const props = defineProps<{
  file: { id: number; name: string }
  removed?: boolean
  disabled?: boolean
  error?: string
}>()
/** What the user typed, without the extension. Undefined when the file is not being renamed. */
const newName = defineModel<string>('newName')

const row = useTemplateRef('row')
const extension = computed(() => splitName(props.file.name).extension)

async function toggleRename(): Promise<void> {
  if (newName.value !== undefined) {
    newName.value = undefined
    return
  }
  newName.value = splitName(props.file.name).stem
  await nextTick()
  const input = row.value?.querySelector('input')
  input?.focus()
  input?.select()
}
</script>

<template>
  <li ref="row" class="flex flex-wrap items-center justify-between gap-x-3">
    <span class="min-w-0 flex-1 text-sm wrap-anywhere">
      <span :class="{ 'text-muted line-through': removed }">{{ file.name }}</span>
      <span v-if="removed" class="block text-danger">Will be deleted when you save</span>
    </span>
    <button
      v-if="!removed"
      type="button"
      class="button-quiet text-sm"
      :disabled="disabled"
      @click="toggleRename"
    >
      {{ newName === undefined ? 'Rename' : 'Keep name' }}
      <span class="sr-only">{{ file.name }}</span>
    </button>
    <!-- The button that removes the file. -->
    <slot />
    <div v-if="newName !== undefined && !removed" class="mt-1 mb-2 w-full">
      <TextField
        v-model="newName"
        label="New name"
        :name="`file-${file.id}`"
        :maxlength="maxFileNameLength - extension.length"
        autocomplete="off"
        :disabled="disabled"
        :hint="extension && `“${extension}” is added to the name.`"
        :error="error"
      />
    </div>
  </li>
</template>
