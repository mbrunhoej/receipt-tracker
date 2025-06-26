<template>
  <div></div>
</template>

<script>
export default {
  name: 'Root',
  async mounted() {
    const token = this.getCookie('token');
    if (token === null) {
      this.$router.push('/login');
      return;
    }

    const username = await this.introspectToken(token);
    if (username === null) {
      this.$router.push('/login');
      return;
    }

    this.$router.push('/home');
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

        console.log('Response:', response);
        console.log('Response URL:', response.url);
        console.log('Response Status:', response.status);
        console.log('Response Headers:', response.headers);
        console.log('Response Text:', await response.text());


        if (!response.ok) {
          console.error('Introspection failed:', response.statusText);
          return null;
        }

        const data = await response.json();
        if (data.active) {
          return data.username || '(unknown)';
        } else {
          return null;
        }
      } catch (error) {
        console.error('Introspection Error:', error.message);
        return null;
      }
    }
  }
}
</script>
