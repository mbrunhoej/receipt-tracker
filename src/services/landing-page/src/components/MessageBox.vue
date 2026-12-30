<script setup lang="ts">
defineProps<{ tone: 'error' | 'success' }>()
</script>

<template>
  <p
    :role="tone === 'error' ? 'alert' : 'status'"
    class="rounded-lg px-3.5 py-2.5 text-sm font-medium wrap-anywhere"
    :class="tone === 'error' ? 'bg-danger-wash text-danger' : 'bg-accent/12 text-accent-strong'"
  >
    <slot />
  </p>
</template>
