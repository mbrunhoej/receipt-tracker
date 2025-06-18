<template>
  <div></div>
</template>

<script>
export default {
  name: 'Root',
  mounted() {
    this.$router.push('/login')
  }
}
</script>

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

      //mounted() {
  //  const token = this.getCookie('token');
  //  if (token) {
  //    this.introspectToken(token);
  //  }
  //}