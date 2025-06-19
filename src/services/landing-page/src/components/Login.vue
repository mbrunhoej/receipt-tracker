<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">
    <div class="w-full max-w-md bg-white p-8 rounded shadow">
      <div class="mb-4">
        <h1 class="text-2xl font-bold text-center" v-if="!isRegistering">Login</h1>
        <h1 class="text-2xl font-bold text-center" v-else>Register</h1>
      </div>

      <form @submit.prevent="handleLogin">
        <div class="mb-4">
          <label class="block text-gray-700">Login Username</label>
          <input v-model="loginUsername" class="w-full px-3 py-2 border rounded" type="text" required />
        </div>
        <div class="mb-4">
          <label class="block text-gray-700">Login Password</label>
          <input v-model="loginPassword" class="w-full px-3 py-2 border rounded" type="password" required />
        </div>
        <button class="w-full bg-blue-500 text-white py-2 px-4 rounded hover:bg-blue-600" type="submit">
          Login
        </button>
      </form>

      <p class="mt-4 text-center text-sm">
        <span>Don't have an account?</span>
        <button @click="redirectToRegister" class="text-blue-500 hover:underline ml-1">
          {{ 'Register' }}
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
  
    async handleLogin() {
      try {
        const response = await fetch(this.apiBaseUrl + '/api/authorization-server/token', {
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
          body: new URLSearchParams({
            username: this.loginUsername,
            password: this.loginPassword
          }),
          credentials: 'include'
        });
        if (!response.ok) throw new Error('Login failed');
        const data = await response.json();
        const token = data.token;
        document.cookie = `token=${data.token}; path=/; max-age=${data.expires_in}; secure; samesite=strict`;
        alert('Logged in successfully!');
        this.$router.push('/home');
      } catch (error) {
        alert(`Login Error: ${error.message}`);
        return;
      }
    },

    async redirectToRegister() {
      this.$router.push('/register')
    }
  },
};
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
