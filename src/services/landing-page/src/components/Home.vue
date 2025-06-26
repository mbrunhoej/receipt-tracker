<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">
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
