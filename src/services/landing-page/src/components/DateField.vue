<script setup lang="ts">
import { computed } from 'vue'

import { t } from '../i18n'
import TextField from './TextField.vue'

const props = defineProps<{ label: string; name: string; purchase: string; error?: string }>()
const value = defineModel<string>({ required: true })

const hint = computed(() =>
  value.value && props.purchase && value.value < props.purchase
    ? t.value.receiptForm.beforePurchase
    : undefined,
)
</script>

<template>
  <TextField
    v-model="value"
    :label="label"
    :name="name"
    type="date"
    max="9999-12-31"
    :hint="hint"
    :error="error"
  />
</template>
