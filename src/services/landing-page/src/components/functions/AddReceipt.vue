<template>
  <div class="w-full max-w-2xl bg-white p-8 rounded shadow">
    <button v-if="!showForm" @click="OpenReceiptForm" class="text-blue-500 hover:underline mb-4">
      {{ 'Add Receipt' }}
    </button>

    <div v-if="showForm" class="border p-4 rounded bg-gray-50">
      <h3 class="text-lg font-semibold mb-4">New Receipt</h3>

      <div class="grid gap-4">
        <div class="grid grid-cols-3 items-center">
          <label class="font-medium col-span-1">Receipt Name:</label>
          <input
            v-model="newReceiptName"
            type="text"
            placeholder="Enter receipt name"
            class="border rounded px-3 py-2 col-span-2"
          />
        </div>

        <div class="grid grid-cols-3 items-center">
          <label class="font-medium col-span-1">Bought At:</label>
          <input
            v-model="newReceiptBoughtAt"
            type="text"
            placeholder="Enter where it was bought"
            class="border rounded px-3 py-2 col-span-2"
          />
        </div>

        <div class="grid grid-cols-3 items-center">
          <label class="font-medium col-span-1">Purchase Date:</label>
          <input
            v-model="newReceiptPurchaseDate"
            type="date"
            class="border rounded px-3 py-2 col-span-2"
          />
        </div>

        <div class="grid grid-cols-3 items-center">
          <label class="font-medium col-span-1">Complaint Expiration:</label>
          <input
            v-model="newReceiptRightOfComplaintExpiration"
            type="date"
            class="border rounded px-3 py-2 col-span-2"
          />
        </div>

        <div class="grid grid-cols-3 items-center">
          <label class="font-medium col-span-1">Warranty Expiration:</label>
          <input
            v-model="newReceiptWarrantyExpiration"
            type="date"
            class="border rounded px-3 py-2 col-span-2"
          />
        </div>
      </div>

      <div class="flex justify-end space-x-2 mt-6">
        <button
          @click="SubmitReceipt"
          class="bg-blue-500 text-white px-4 py-2 rounded hover:bg-blue-600"
        >
          Save
        </button>
        <button
          @click="CancelForm"
          class="bg-gray-300 px-4 py-2 rounded hover:bg-gray-400"
        >
          Cancel
        </button>
      </div>
    </div>
  </div>
</template>

<script lang="ts">
import { defineComponent } from 'vue';
import { ref } from 'vue'
import { useRouter } from 'vue-router';

export default defineComponent({
  name: 'AddReceipt',
  emits: ['created'],
  setup(_, { emit }) {
    const router = useRouter();

    const showForm = ref(false)
    const newReceiptName = ref('')
    const newReceiptPurchaseDate = ref('')
    const newReceiptRightOfComplaintExpiration = ref('')
    const newReceiptWarrantyExpiration = ref('')
    const newReceiptBoughtAt = ref('')

    function getCookie(name: string): string | null {
      const value = `; ${document.cookie}`;
      const parts = value.split(`; ${name}=`);
      if (parts.length === 2) return parts.pop()?.split(';').shift() || null;
      return null;
    }

    function OpenReceiptForm(): void {
      showForm.value = true
      newReceiptName.value = ''
      newReceiptPurchaseDate.value = ''
      newReceiptRightOfComplaintExpiration.value = ''
      newReceiptWarrantyExpiration.value = ''
      newReceiptBoughtAt.value = ''
    }

    async function SubmitReceipt(): Promise<void> {
      if (!newReceiptName.value.trim()) {
        alert('Enter a receipt name.');
        return;
      }

      const response = await fetch(`api/receipt-manager/receipt`, {
        method: 'POST',
        headers: { 
          'Content-Type': 'application/x-www-form-urlencoded' ,
          'Authorization': `Bearer ${getCookie('token')}`
        },
        body: new URLSearchParams({
          name: newReceiptName.value,
          rightOfComplaintExpiration: newReceiptRightOfComplaintExpiration.value,
          warrantyExpiration: newReceiptWarrantyExpiration.value,
          purchaseDate: newReceiptPurchaseDate.value,
          boughtAt: newReceiptBoughtAt.value
        }),
      });

      if (response.status === 401) {
        router.push('/login');
        return;
      }

      if (!response.ok) {
        alert('The receipt could not be saved.');
        return;
      }
      ResetForm()
      emit('created')
    }

    function CancelForm(): void {
      ResetForm()
    }

    function ResetForm(): void {
      showForm.value = false
      newReceiptName.value = ''
      newReceiptPurchaseDate.value = ''
      newReceiptRightOfComplaintExpiration.value = ''
      newReceiptWarrantyExpiration.value = ''
      newReceiptBoughtAt.value = ''
    }

    return {
      OpenReceiptForm,
      SubmitReceipt,
      CancelForm,
      ResetForm,
      showForm,
      newReceiptName,
      newReceiptPurchaseDate,
      newReceiptRightOfComplaintExpiration,
      newReceiptWarrantyExpiration,
      newReceiptBoughtAt,
    };
  },

});
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
