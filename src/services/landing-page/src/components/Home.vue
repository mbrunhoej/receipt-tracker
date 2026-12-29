<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">

    <div>
      <AddReceipt />
    </div>

    <div>
      <ReceiptList />
    </div>

    <div>
      <SignOut />
    </div>

  </div>
</template>

<script lang="ts">
import AddReceipt from './functions/AddReceipt.vue';
import ReceiptList from './functions/ReceiptList.vue';
import SignOut from './functions/SignOut.vue';
import { defineComponent } from 'vue';

export default defineComponent({
  name: 'Home',
  
  components: {
    AddReceipt,
    ReceiptList,
    SignOut,
  },

});
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
