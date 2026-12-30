<script setup lang="ts">
import { ref, useId } from 'vue'

import { acceptedFiles, fileProblem, type NewFile } from '../api'
import { t, type Text } from '../i18n'
import FileRow from './FileRow.vue'

defineProps<{
  label: string
  disabled?: boolean
  /** What the user typed to rename files, by id. */
  newNames: Record<number, string>
  errors: Partial<Record<`file-${number}`, Text>>
}>()
defineEmits<{ rename: [id: number, name: string | undefined] }>()
const files = defineModel<NewFile[]>({ required: true })

const id = useId()
const problem = ref<Text | null>(null)
let lastId = 0

function add(event: Event): void {
  const input = event.currentTarget as HTMLInputElement
  const chosen = [...(input.files ?? [])]
  // Otherwise choosing the same file again after removing it would not count as a change.
  input.value = ''
  const added: NewFile[] = []
  const problems: Text[] = []
  for (const content of chosen) {
    const reason = fileProblem(content)
    if (reason) problems.push((t) => t.files.rejected(content.name, reason(t)))
    else added.push({ id: --lastId, name: content.name, content })
  }
  problem.value = problems.length
    ? (t) => problems.map((problem) => problem(t)).join(' ')
    : null
  files.value = [...files.value, ...added]
}

function remove(id: number): void {
  files.value = files.value.filter((file) => file.id !== id)
}
</script>

<template>
  <div>
    <label :for="id" class="mb-1.5 block text-sm font-semibold">{{ label }}</label>
    <!-- The browser writes the text of a file input in its own language, so the input lies invisible
         on top of a text of ours. -->
    <div
      class="relative inline-flex min-h-11 items-center rounded-lg border border-edge bg-paper px-4 text-sm font-semibold outline-offset-2 outline-accent has-focus-visible:outline-2"
      :class="{ 'opacity-60': disabled }"
    >
      <span aria-hidden="true">{{ t.files.choose }}</span>
      <input
        :id="id"
        type="file"
        multiple
        :accept="acceptedFiles"
        :disabled="disabled"
        :aria-describedby="problem ? `${id}-note` : undefined"
        class="absolute inset-0 w-full cursor-pointer opacity-0 file:h-full file:w-full file:cursor-pointer disabled:cursor-default"
        @change="add"
      />
    </div>
    <p v-if="problem" :id="`${id}-note`" role="alert" class="mt-1.5 text-sm font-medium text-danger">
      {{ problem(t) }}
    </p>
    <ul v-if="files.length" class="mt-2 grid gap-1" :aria-label="t.files.toAttach">
      <FileRow
        v-for="file in files"
        :key="file.id"
        :file="file"
        :new-name="newNames[file.id]"
        :disabled="disabled"
        :error="errors[`file-${file.id}`]?.(t)"
        @update:new-name="$emit('rename', file.id, $event)"
      >
        <button
          type="button"
          class="button-quiet text-sm"
          :disabled="disabled"
          :aria-label="`${t.files.remove} ${file.name}`"
          @click="remove(file.id)"
        >
          {{ t.files.remove }}
        </button>
      </FileRow>
    </ul>
  </div>
</template>
