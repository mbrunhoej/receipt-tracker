<template>
  <div class="p-4 text-center">
    <h1 class="text-2xl font-semibold mb-4">Welcome!</h1>
    <button @click="handleSignOut" class="bg-blue-500 text-white px-4 py-2 rounded hover:bg-blue-600">
      Sign Out
    </button>
  </div>
</template>

<script>
export default {
  name: 'Home',
  methods: {
    handleSignOut() {
      document.cookie = "token=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;";
      this.$router.push('/')
    }
  }
}
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>