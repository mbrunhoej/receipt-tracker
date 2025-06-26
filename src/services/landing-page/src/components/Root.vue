<template>
  <div></div>
</template>

<script lang="ts" setup>
import { onMounted } from 'vue';
import { useRouter } from 'vue-router';

const router = useRouter();

onMounted(async () => {
  const token = getCookie('token');
  if (!token) {
    router.push('/login');
    return;
  }

  const username = await introspectToken(token);
  if (!username) {
    router.push('/login');
    return;
  }

  router.push('/home');
});

function getCookie(name: string): string | null {
  const value = `; ${document.cookie}`;
  const parts = value.split(`; ${name}=`);
  if (parts.length === 2) return parts.pop()?.split(';').shift() || null;
  return null;
}

async function introspectToken(token: string): Promise<string | null> {
  try {
    const response = await fetch('/api/authorization-server/introspect', {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({ token }),
      credentials: 'include'
    });

    if (!response.ok) {
      console.error('Introspection failed:', response.statusText);
      return null;
    }

    const data = await response.json();
    return data.active ? data.username ?? '(unknown)' : null;
  } catch (error: any) {
    console.error('Introspection error:', error.message);
    return null;
  }
}
</script>
