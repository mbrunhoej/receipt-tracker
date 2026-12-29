<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">

  <div class="p-4">
    <table class="w-full border border-gray-300 mb-4">
      <thead class="bg-gray-100">
        <tr>
          <th class="text-left p-2 border-b">Name</th>
          <th class="text-left p-2 border-b">Shop</th>
          <th class="text-left p-2 border-b">Purchase Date</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="item in paginatedItems" :key="item.id" class="hover:bg-gray-50">
          <td class="p-2 border-b">{{ item.name }}</td>
          <td class="p-2 border-b">{{ item.shop }}</td>
          <td class="p-2 border-b">{{ item.purchaseDate?.slice(0, 10) }}</td>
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
        :disabled="currentPage >= totalPages"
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
import { useRouter } from 'vue-router';

interface Receipt {
  id: number;
  name: string;
  shop: string | null;
  purchaseDate: string | null;
}

const itemsPerPage = 10;

export default defineComponent({
  name: 'ReceiptList',
  setup() {
    const router = useRouter();

    const currentPage = ref(1);
    const receiptCount = ref(0);
    const paginatedItems = ref<Array<Receipt>>([]);
    const totalPages = computed(() => Math.max(1, Math.ceil(receiptCount.value / itemsPerPage)));

    async function getJson(url: string): Promise<any> {
      const response = await fetch(url, {
        headers: { 'Authorization': `Bearer ${getCookie('token')}` },
      });

      if (response.status === 401) router.push('/login');
      if (!response.ok) throw new Error('Failed to fetch receipts');

      return response.json();
    }

    async function loadPage(page: number): Promise<void> {
      const start = (page - 1) * itemsPerPage;
      try {
        receiptCount.value = (await getJson('api/receipt-manager/receipt/count')).count;
        paginatedItems.value = (
          await getJson(`api/receipt-manager/receipts?start=${start}&amount=${itemsPerPage}`)
        ).receipts;
        currentPage.value = page;
      } catch (error) {
        console.error(error);
      }
    }

    function nextPage() {
      if (currentPage.value < totalPages.value) loadPage(currentPage.value + 1);
    }

    function previousPage() {
      if (currentPage.value > 1) loadPage(currentPage.value - 1);
    }

    function getCookie(name: string): string | null {
      const value = `; ${document.cookie}`;
      const parts = value.split(`; ${name}=`);
      if (parts.length === 2) return parts.pop()?.split(';').shift() || null;
      return null;
    }

    loadPage(1)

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
