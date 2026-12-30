<script setup lang="ts">
import { computed, ref, useId } from 'vue'

// Other attributes, such as maxlength and autocomplete, go to the input.
defineOptions({ inheritAttrs: false })
const props = defineProps<{ label: string; type?: string; hint?: string; error?: string }>()
const value = defineModel<string>({ required: true })

const id = useId()
const revealed = ref(false)
const inputType = computed(() => (revealed.value ? 'text' : (props.type ?? 'text')))
</script>

<template>
  <div>
    <label :for="id" class="mb-1.5 block text-sm font-semibold">{{ label }}</label>
    <div class="relative">
      <input
        :id="id"
        v-model="value"
        v-bind="$attrs"
        :type="inputType"
        class="input"
        :class="{ 'pr-16': type === 'password' }"
        :aria-invalid="error ? true : undefined"
        :aria-describedby="error || hint ? `${id}-note` : undefined"
      />
      <button
        v-if="type === 'password'"
        type="button"
        class="absolute inset-y-0 right-0 rounded-lg px-3 text-sm font-semibold text-accent"
        :aria-label="revealed ? 'Hide password' : 'Show password'"
        @click="revealed = !revealed"
      >
        {{ revealed ? 'Hide' : 'Show' }}
      </button>
    </div>
    <p
      v-if="error || hint"
      :id="`${id}-note`"
      class="mt-1.5 text-sm"
      :class="error ? 'font-medium text-danger' : 'text-muted'"
    >
      {{ error || hint }}
    </p>
  </div>
</template>
