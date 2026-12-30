<script setup lang="ts">
import { computed } from 'vue'

import { dateOnly, deadline, formatDate } from '../deadlines'

const props = defineProps<{
  label: string
  expiry: string | null
  purchase: string | null
  now: string
}>()

const state = computed(() => deadline(props.expiry, props.purchase, props.now))
</script>

<template>
  <div class="min-w-0">
    <dt class="text-sm text-muted">{{ label }}</dt>
    <dd v-if="state.status === 'none'" class="mt-0.5 text-sm text-muted">{{ state.text }}</dd>
    <dd v-else>
      <span
        class="mt-0.5 inline-block font-semibold"
        :class="{
          'text-muted': state.status === 'expired',
          'text-accent': state.status === 'active',
          '-mx-1.5 rounded bg-soon-wash px-1.5 text-soon': state.status === 'soon',
        }"
      >
        {{ state.text }}
      </span>
      <span class="block font-mono text-[0.8125rem] text-muted">
        {{ formatDate(dateOnly(expiry)) }}
      </span>
      <!-- How much of the period is left. The text above says the same. -->
      <span
        v-if="state.remaining !== null"
        aria-hidden="true"
        class="mt-2 block h-1 max-w-36 overflow-hidden rounded-full bg-line"
      >
        <span
          class="block h-full rounded-full"
          :class="state.status === 'soon' ? 'min-w-1 bg-soon-bar' : 'bg-accent'"
          :style="{ width: `${state.remaining * 100}%` }"
        />
      </span>
    </dd>
  </div>
</template>
