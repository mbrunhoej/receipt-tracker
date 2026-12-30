<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'

import { language, languageName, languages } from '../i18n'

const route = useRoute()
const others = computed(() => languages.filter((code) => code !== language.value))
</script>

<!-- Links, because each language has its own address. Every name is in its own language, so that
     whoever needs it can read it. -->
<template>
  <RouterLink
    v-for="code in others"
    :key="code"
    :to="{ params: { language: code }, query: route.query, hash: route.hash }"
    class="button-quiet"
    :lang="code"
    :hreflang="code"
  >
    {{ languageName(code) }}
  </RouterLink>
</template>
