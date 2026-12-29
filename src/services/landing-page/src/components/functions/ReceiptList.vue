<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">

  <div class="p-4">
    <table class="w-full border border-gray-300 mb-4">
      <thead class="bg-gray-100">
        <tr>
          <th class="text-left p-2 border-b">Name</th>
          <th class="text-left p-2 border-b">Creation Date</th>
          <th class="text-left p-2 border-b">Documents Count</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="item in paginatedItems" :key="item.id" class="hover:bg-gray-50">
          <td class="p-2 border-b">{{ item.name }}</td>
          <td class="p-2 border-b">{{ item.creationDate }}</td>
          <td class="p-2 border-b">{{ item.documentsCount }}</td>
        </tr>
      </tbody>
    </table>

    <div class="flex justify-between">
      <button 
        @click="previousPage" 
        :disabled="currentPage === 1"
        class="px-3 py-1 border rounded disabled:opacity-50"
      >
        Prev
      </button>
      <span>Page {{ currentPage }} of {{ totalPages }}</span>
      <button 
        @click="nextPage" 
        :disabled="currentPage === totalPages"
        class="px-3 py-1 border rounded disabled:opacity-50"
      >
        Next
      </button>
    </div>
  </div>

  </div>
</template>

<script lang="ts">
import { defineComponent } from 'vue';
import { ref, computed } from 'vue'

export default defineComponent({
  name: 'ReceiptList',
  setup() {

    class Receipt {
      id: number;
      name: string;
      creationDate: string;
      documentsCount: number;
    }

    const itemsPerPage = ref(10);
    const currentPage = ref(1);
    const totalPages = computed(() => Math.ceil(paginatedItems.value.length / itemsPerPage.value));

    const paginatedItems = ref<Array<Receipt>>([]);

    async function getReceiptCount(): Promise<number> {
      const response = await fetch(`api/receipt-manager/receipt/count`, {
        method: 'GET',
        headers: { 
          'Content-Type': 'application/x-www-form-urlencoded' ,
          'Authorization': `Bearer ${getCookie('token')}`
        },
      });

      if (!response.ok) throw new Error('Failed to fetch receipts');

      const count = (await response.json()).count

      return count;
    }

    async function getReceipts(begin: number, amount: number): Promise<Array<Object>> {

      const url = `api/receipt-manager/receipts?start=${begin}&amount=${amount}`;

      const response = await fetch(url, {
        method: 'GET',
        headers: { 
          'Content-Type': 'application/x-www-form-urlencoded' ,
          'Authorization': `Bearer ${getCookie('token')}`
        },
      });

      if (!response.ok) throw new Error('Failed to fetch receipts');

      const receipts = (await response.json()).receipts

      return receipts;
    }

    async function updateTable(): Promise<void> {

      const receiptCount = await getReceiptCount()
      const itemsPerPage = 10;

      const totalPages = computed(() => Math.ceil(receiptCount / itemsPerPage));

      const items = ref<Array<Object>>([]);
      const currentPage = ref(1);

      const paginatedItems = ref<Array<Object>>([]);

      async function loadPage(page: number) {
        const start = (page - 1) * itemsPerPage;
        const receipts = await getReceipts(start, itemsPerPage);
        paginatedItems.value = receipts;
      }

      await loadPage(currentPage.value);  
    }

    async function init(): Promise<void> {
      console.log("init")
      await updateTable()
    }

    function nextPage() {
      if (currentPage.value < totalPages.value) currentPage.value++
    }

    function previousPage() {
      if (currentPage.value > 1) currentPage.value--
    }

    function getCookie(name: string): string | null {
      const value = `; ${document.cookie}`;
      const parts = value.split(`; ${name}=`);
      if (parts.length === 2) return parts.pop()?.split(';').shift() || null;
      return null;
    }

    init()

    return {
      currentPage,
      totalPages,
      paginatedItems,
      previousPage,
      nextPage,
    };
  },

});
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
