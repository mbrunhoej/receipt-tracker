<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'

import { errorText, signIn } from '../api'
import AuthSheet from '../components/AuthSheet.vue'
import MessageBox from '../components/MessageBox.vue'
import TextField from '../components/TextField.vue'
import { t, type Text } from '../i18n'
import { saveToken, signInNotice, signInUsername } from '../session'

const router = useRouter()
const username = ref(signInUsername.value)
const password = ref('')
const error = ref<Text | null>(null)
const busy = ref(false)

async function submit(): Promise<void> {
  if (busy.value) return
  signInNotice.value = null
  error.value = null
  if (!username.value || !password.value) {
    error.value = (t) => t.login.incomplete
    return
  }
  busy.value = true
  try {
    saveToken(await signIn(username.value, password.value))
    await router.push({ name: 'home' })
  } catch (cause) {
    error.value = errorText(cause)
  } finally {
    busy.value = false
  }
}

onUnmounted(() => {
  signInNotice.value = null
  signInUsername.value = ''
})
</script>

<template>
  <AuthSheet :heading="t.login.heading" :intro="t.login.intro">
    <form class="mt-6 grid gap-4" novalidate @submit.prevent="submit">
      <MessageBox v-if="error" tone="error">{{ error(t) }}</MessageBox>
      <MessageBox v-else-if="signInNotice" tone="success">{{ signInNotice(t) }}</MessageBox>
      <TextField
        v-model="username"
        :label="t.common.username"
        name="username"
        autocomplete="username"
        autocapitalize="none"
        spellcheck="false"
      />
      <TextField
        v-model="password"
        :label="t.common.password"
        type="password"
        name="password"
        autocomplete="current-password"
      />
      <button class="button-primary mt-2" :disabled="busy">
        {{ busy ? t.login.busy : t.login.submit }}
      </button>
    </form>
    <template #footer>
      {{ t.login.newHere }}
      <RouterLink :to="{ name: 'register' }" class="link">{{ t.login.createAccount }}</RouterLink>
    </template>
  </AuthSheet>
</template>
