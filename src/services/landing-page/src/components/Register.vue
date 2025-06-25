<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">
    <div class="w-full max-w-md bg-white p-8 rounded shadow">
      <div class="mb-4">
        <h1 class="text-2xl font-bold text-center" v-if="!isRegistering">Login</h1>
        <h1 class="text-2xl font-bold text-center" v-else>Register</h1>
      </div>

      <form @submit.prevent="handleRegister">
        <div class="mb-4">
          <label class="block text-gray-700">Register Username</label>
          <input v-model="username" class="w-full px-3 py-2 border rounded" type="text" required />
        </div>
        <div class="mb-4">
          <label class="block text-gray-700">Register Password</label>
          <input v-model="password" class="w-full px-3 py-2 border rounded" type="password" required />
        </div>
        <button class="w-full bg-green-500 text-white py-2 px-4 rounded hover:bg-green-600" type="submit">
          Register
        </button>
      </form>

      <p class="mt-4 text-center text-sm">
        <span>Already have an account?</span>
        <button @click="redirectToLogin" class="text-blue-500 hover:underline ml-1">
          {{ "Login" }}
        </button>
      </p>
    </div>
  </div>
</template>

<script>
export default {
  name: 'Login',
  data() {
    return {
      apiBaseUrl: "https://receipt-tracker.lan",
      username: '',
      password: '',
    };
  },
  methods: {

    async handleRegister() {
      try {
        const response = await fetch(this.apiBaseUrl + '/api/user-manager/user', {
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded'},
          body: new URLSearchParams({
            username: this.registerUsername,
            password: this.registerPassword
          }),
          credentials: 'include'
        });
        if (!response.ok) throw new Error('Registration failed');
        const data = await response.json();
        alert('Registered successfully!');
        this.$router.push('/login')
      } catch (error) {
        alert(`Registration Error: ${error.message}`);
      }
    },
    async redirectToLogin() {
      this.$router.push('/login')
    }
  }
};
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
