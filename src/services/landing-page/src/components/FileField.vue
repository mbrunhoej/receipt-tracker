<script setup lang="ts">
import { ref, useId } from 'vue'

import { acceptedFiles, fileProblem, type NewFile } from '../api'
import FileRow from './FileRow.vue'

defineProps<{
  label: string
  disabled?: boolean
  /** What the user typed to rename files, by id. */
  newNames: Record<number, string>
  errors: Partial<Record<`file-${number}`, string>>
}>()
defineEmits<{ rename: [id: number, name: string | undefined] }>()
const files = defineModel<NewFile[]>({ required: true })

const id = useId()
const problem = ref('')
let lastId = 0

function add(event: Event): void {
  const input = event.currentTarget as HTMLInputElement
  const chosen = [...(input.files ?? [])]
  // Otherwise choosing the same file again after removing it would not count as a change.
  input.value = ''
  const rejected = chosen.filter((file) => fileProblem(file))
  problem.value = rejected.map((file) => `“${file.name}”: ${fileProblem(file)}`).join(' ')
  const added = chosen
    .filter((file) => !rejected.includes(file))
    .map((content) => ({ id: --lastId, name: content.name, content }))
  files.value = [...files.value, ...added]
}

function remove(id: number): void {
  files.value = files.value.filter((file) => file.id !== id)
}
</script>

<template>
  <div>
    <label :for="id" class="mb-1.5 block text-sm font-semibold">{{ label }}</label>
    <!-- Its own text is transparent: it says that no file is chosen, because add() empties it. -->
    <input
      :id="id"
      type="file"
      multiple
      :accept="acceptedFiles"
      :disabled="disabled"
      :aria-describedby="problem ? `${id}-note` : undefined"
      class="block w-full text-sm text-transparent file:mr-3 file:min-h-11 file:cursor-pointer file:rounded-lg file:border file:border-solid file:border-edge file:bg-paper file:px-4 file:font-semibold file:text-ink"
      @change="add"
    />
    <p v-if="problem" :id="`${id}-note`" role="alert" class="mt-1.5 text-sm font-medium text-danger">
      {{ problem }}
    </p>
    <ul v-if="files.length" class="mt-2 grid gap-1" aria-label="Files to attach">
      <FileRow
        v-for="file in files"
        :key="file.id"
        :file="file"
        :new-name="newNames[file.id]"
        :disabled="disabled"
        :error="errors[`file-${file.id}`]"
        @update:new-name="$emit('rename', file.id, $event)"
      >
        <button
          type="button"
          class="button-quiet text-sm"
          :disabled="disabled"
          :aria-label="`Remove ${file.name}`"
          @click="remove(file.id)"
        >
          Remove
        </button>
      </FileRow>
    </ul>
  </div>
</template>
