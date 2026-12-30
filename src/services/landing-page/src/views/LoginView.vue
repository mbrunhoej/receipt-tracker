<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'

import { signIn } from '../api'
import AuthSheet from '../components/AuthSheet.vue'
import MessageBox from '../components/MessageBox.vue'
import TextField from '../components/TextField.vue'
import { saveToken, signInNotice, signInUsername } from '../session'

const router = useRouter()
const username = ref(signInUsername.value)
const password = ref('')
const error = ref('')
const busy = ref(false)

async function submit(): Promise<void> {
  if (busy.value) return
  signInNotice.value = ''
  error.value = ''
  if (!username.value || !password.value) {
    error.value = 'Enter your username and password.'
    return
  }
  busy.value = true
  try {
    saveToken(await signIn(username.value, password.value))
    await router.push('/home')
  } catch (cause) {
    error.value = (cause as Error).message
  } finally {
    busy.value = false
  }
}

onUnmounted(() => {
  signInNotice.value = ''
  signInUsername.value = ''
})
</script>

<template>
  <AuthSheet heading="Sign in" intro="See which purchases are still covered.">
    <form class="mt-6 grid gap-4" novalidate @submit.prevent="submit">
      <MessageBox v-if="error" tone="error">{{ error }}</MessageBox>
      <MessageBox v-else-if="signInNotice" tone="success">{{ signInNotice }}</MessageBox>
      <TextField
        v-model="username"
        label="Username"
        name="username"
        autocomplete="username"
        autocapitalize="none"
        spellcheck="false"
      />
      <TextField
        v-model="password"
        label="Password"
        type="password"
        name="password"
        autocomplete="current-password"
      />
      <button class="button-primary mt-2" :disabled="busy">
        {{ busy ? 'Signing in…' : 'Sign in' }}
      </button>
    </form>
    <template #footer>
      New here? <RouterLink to="/register" class="link">Create an account</RouterLink>
    </template>
  </AuthSheet>
</template>
