<script setup lang="ts">
import type { Receipt } from '../api'
import { dateOnly, formatDate } from '../deadlines'
import { t } from '../i18n'
import DeadlineCell from './DeadlineCell.vue'
import ReceiptFiles from './ReceiptFiles.vue'

defineProps<{ receipt: Receipt; now: string }>()
defineEmits<{ edit: []; unauthenticated: [] }>()
</script>

<template>
  <li
    class="grid gap-x-6 gap-y-3 border-t border-dashed border-line px-5 py-5 sm:px-7 md:grid-cols-[minmax(0,1fr)_minmax(0,22rem)]"
  >
    <div class="min-w-0">
      <div class="flex items-start justify-between gap-3">
        <h2 class="min-w-0 text-lg leading-snug font-semibold wrap-anywhere">{{ receipt.name }}</h2>
        <button type="button" class="button-quiet -mt-2 text-sm" @click="$emit('edit')">
          {{ t.receipt.edit }}
          <span class="sr-only">{{ receipt.name }}</span>
        </button>
      </div>
      <p class="mt-0.5 wrap-anywhere text-muted">{{ receipt.shop || t.receipt.noShop }}</p>
      <p class="mt-1 text-sm text-muted">
        <template v-if="receipt.purchaseDate">
          {{ t.receipt.bought }}
          <span class="font-mono text-[0.8125rem]">
            {{ formatDate(dateOnly(receipt.purchaseDate)) }}
          </span>
        </template>
        <template v-else>{{ t.receipt.noPurchaseDate }}</template>
      </p>
    </div>
    <dl class="grid grid-cols-2 gap-4">
      <DeadlineCell
        :label="t.common.rightOfComplaint"
        :expiry="receipt.rightOfComplaintExpiration"
        :purchase="receipt.purchaseDate"
        :now="now"
      />
      <DeadlineCell
        :label="t.common.warranty"
        :expiry="receipt.warrantyExpiration"
        :purchase="receipt.purchaseDate"
        :now="now"
      />
    </dl>
    <ReceiptFiles
      v-if="receipt.files.length"
      class="md:col-span-2"
      :files="receipt.files"
      @unauthenticated="$emit('unauthenticated')"
    />
  </li>
</template>
