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

<script>
export default {
  name: 'Home',
  data() {
    return {
      apiBaseUrl: "https://receipt-tracker.lan",
    };
  },
  methods: {
    SignOut() {
      document.cookie = "token=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;";
      this.$router.push('/')
    }
  },
};
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
