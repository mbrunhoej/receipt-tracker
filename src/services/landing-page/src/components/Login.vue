<template>
  <div class="min-h-screen flex items-center justify-center bg-gray-100">
    <div class="w-full max-w-md bg-white p-8 rounded shadow">
      <div class="mb-4">
        <h1 class="text-2xl font-bold text-center" v-if="!isRegistering">Login</h1>
        <h1 class="text-2xl font-bold text-center" v-else>Register</h1>
      </div>

      <form v-if="!isRegistering" @submit.prevent="handleLogin">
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

      <form v-else @submit.prevent="handleRegister">
        <div class="mb-4">
          <label class="block text-gray-700">Register Username</label>
          <input v-model="registerUsername" class="w-full px-3 py-2 border rounded" type="text" required />
        </div>
        <div class="mb-4">
          <label class="block text-gray-700">Register Password</label>
          <input v-model="registerPassword" class="w-full px-3 py-2 border rounded" type="password" required />
        </div>
        <button class="w-full bg-green-500 text-white py-2 px-4 rounded hover:bg-green-600" type="submit">
          Register
        </button>
      </form>

      <p class="mt-4 text-center text-sm">
        <span v-if="!isRegistering">Don't have an account?</span>
        <span v-else>Already have an account?</span>
        <button @click="isRegistering = !isRegistering" class="text-blue-500 hover:underline ml-1">
          {{ isRegistering ? 'Login' : 'Register' }}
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
      loginUsername: '',
      loginPassword: '',
      registerUsername: '',
      registerPassword: '',
      isRegistering: false
    };
  },
  methods: {

    getCookie(name) {
      const value = `; ${document.cookie}`;
      const parts = value.split(`; ${name}=`);
      if (parts.length === 2) return parts.pop().split(';').shift();
      return null;
    },

    async introspectToken(token) {
      try {
        const response = await fetch(this.apiBaseUrl + '/api/authorization-server/introspect', {
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
          body: new URLSearchParams({ token }),
          credentials: 'include'
        });
        if (!response.ok) throw new Error('Token introspection failed');
        const data = await response.json();

        if (data.active) {
          this.isLoggedIn = true;
          this.introspectedUsername = data.username || '(unknown)';
        } else {
          this.isLoggedIn = false;
        }
      } catch (error) {
        console.error('Introspection Error:', error.message);
        this.isLoggedIn = false;
      }
    },

    handleLogout() {
      // Clear cookie by setting expiration in the past
      document.cookie = 'token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 UTC; secure; samesite=strict';
      this.isLoggedIn = false;
      this.introspectedUsername = '';
      alert('Logged out successfully!');
    },
  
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
      } catch (error) {
        alert(`Login Error: ${error.message}`);
        return;
      }
    },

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
      } catch (error) {
        alert(`Registration Error: ${error.message}`);
      }
    }




  },


  mounted() {
    const token = this.getCookie('token');
    if (token) {
      this.introspectToken(token);
    }
  }

};
</script>

<style>
body {
  font-family: Arial, sans-serif;
}
</style>
