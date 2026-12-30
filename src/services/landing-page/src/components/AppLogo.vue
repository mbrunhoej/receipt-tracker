<script setup lang="ts">
import { t } from '../i18n'
</script>

<template>
  <span class="inline-flex items-center gap-2.5 text-lg font-bold tracking-tight">
    <img src="/favicon.svg" alt="" class="size-8" />
    {{ t.app.name }}
  </span>
</template>
