<script setup lang="ts">
import AppLogo from './AppLogo.vue'
import LanguageSwitch from './LanguageSwitch.vue'

defineProps<{ heading: string; intro: string }>()
</script>

<template>
  <main class="grid min-h-dvh content-center justify-items-center px-4 py-10">
    <AppLogo class="mb-6" />
    <div class="sheet-shadow w-full max-w-sm">
      <div class="sheet printing px-6 pt-8 pb-10 sm:px-8">
        <h1 class="text-2xl font-bold tracking-tight">{{ heading }}</h1>
        <p class="mt-1.5 text-muted">{{ intro }}</p>
        <slot />
        <p class="mt-7 border-t border-dashed border-edge pt-5 text-center text-sm text-muted">
          <slot name="footer" />
        </p>
      </div>
    </div>
    <div class="mt-4 flex flex-wrap justify-center"><LanguageSwitch /></div>
  </main>
</template>
