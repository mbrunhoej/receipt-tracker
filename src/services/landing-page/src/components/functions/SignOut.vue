<template>
  <div>
    <p class="mt-6 text-center text-sm">
      <button @click="SignOut" class="text-blue-500 hover:underline">
        Logout
      </button>
    </p>
  </div>
</template>

<script lang="ts">
import { defineComponent } from 'vue';
import { useRouter } from 'vue-router';

export default defineComponent({
  name: 'SignOut',
  setup() {
    const router = useRouter();

    function getCookie(name: string): string | null {
      const value = `; ${document.cookie}`;
      const parts = value.split(`; ${name}=`);
      if (parts.length === 2) return parts.pop()?.split(';').shift() || null;
      return null;
    }

    function SignOut(): void {
      document.cookie = "token=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;";
      router.push('/');
    }

    return {
      SignOut,
    };
  },
});
</script>