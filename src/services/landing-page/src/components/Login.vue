<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">
    <div class="w-full max-w-md bg-white p-8 rounded shadow">
      <form @submit.prevent="handleLogin">
        <div class="mb-4">
          <label class="block text-gray-700">Login Username</label>
          <input v-model="username" class="w-full px-3 py-2 border rounded" type="text" required />
        </div>
        <div class="mb-4">
          <label class="block text-gray-700">Login Password</label>
          <input v-model="password" class="w-full px-3 py-2 border rounded" type="password" required />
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

<script lang="ts">
import { defineComponent } from 'vue';

export default defineComponent({
  name: 'Login',
  data() {
    return {
      username: '' as string,
      password: '' as string,
    };
  },
  methods: {
    async handleLogin(): Promise<void> {
      try {
        const response = await fetch(`api/authorization-server/token`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
          body: new URLSearchParams({
            username: this.username,
            password: this.password
          }),
          credentials: 'include'
        });

        if (!response.ok) throw new Error('Login failed');

        const data: { token: string; expires_in: number } = await response.json();
        console.log(data)
        document.cookie = `token=${data.token}; path=/; max-age=${data.expires_in}; samesite=strict`;
        this.$router.push('/home');
      } catch (error: unknown) {
        if (error instanceof Error) {
          alert(`Login Error: ${error.message}`);
        } else {
          alert(`An unexpected error occurred`);
        }
      }
    },

    redirectToRegister(): void {
      this.$router.push('/register');
    }
  },
});
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
