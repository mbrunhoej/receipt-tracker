<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">


    <!-- Add Receipt Button -->
    <button @click="OpenReceiptFrom" class="text-blue-500 hover:underline ml-1">
      {{ 'Add Receipt' }}
    </button>

    <!-- Receipt Form -->
    <div v-if="showForm" class="mt-4 border p-4 rounded bg-gray-50">
      <h3 class="text-lg font-semibold mb-2">New Receipt</h3>
      <input
        v-model="newReceipt"
        type="text"
        placeholder="Enter receipt name"
        class="border rounded px-3 py-2 w-full mb-2"
      />
      <div class="flex justify-end space-x-2">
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

    <div class="w-full max-w-md bg-white p-8 rounded shadow">
      <p class="mt-4 text-center text-sm">
        <button @click="SignOut" class="text-blue-500 hover:underline ml-1">
          {{ 'Logout' }}
        </button>
      </p>
    </div>

  </div>
</template>

<script lang="ts">
import { defineComponent } from 'vue';
import { ref } from 'vue'

export default defineComponent({
  name: 'Home',
  setup() {

    const showForm = ref(false)
    const newReceipt = ref('')
    const selectedReceipt = ref('')

    const receipts: string[] = []

    function OpenReceiptFrom(): void {
      console.log("showForm", showForm.value)
      showForm.value = true
      console.log("showForm", showForm.value)
      newReceipt.value = ''
    }

    function SubmitReceipt(): void {
      const name = newReceipt.value.trim()
      if (name && !receipts.includes(name)) {
        receipts.push(name)
        selectedReceipt.value = name
      }
      ResetForm()
    }

    function CancelForm(): void {
      ResetForm()
    }

    function ResetForm(): void {
      newReceipt.value = ''
      showForm.value = false
    }

    function SignOut(): void {
      document.cookie = "token=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;";
      this.$router.push('/');
    }

    return {
      OpenReceiptFrom,
      SubmitReceipt,
      CancelForm,
      ResetForm,
      SignOut,
      showForm,
      newReceipt,
    };
  },

});
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
