<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">
    <div class="w-full max-w-md bg-white p-8 rounded shadow">
      <p class="mt-4 text-center text-sm">
        <button @click="SignOut" class="text-blue-500 hover:underline ml-1">
          {{ 'Logout' }}
        </button>
      </p>
    </div>

    <div>
      <form @submit.prevent="handleUpload" class="flex flex-col items-center sm:flex-row sm:space-x-2">
        <input type="file" @change="onFileChange" class="mb-2 sm:mb-0" />
        <button type="submit" class="bg-blue-500 text-white px-3 py-1 rounded hover:bg-blue-600">
          Upload
        </button>
      </form>
    </div>

  </div>
</template>

<script lang="ts">
import { defineComponent } from 'vue';

export default defineComponent({
  name: 'Home',
  setup() {

    function SignOut(): void {
      document.cookie = "token=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;";
      this.$router.push('/');
    }

    return {
      SignOut,
    };
  },
});
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
