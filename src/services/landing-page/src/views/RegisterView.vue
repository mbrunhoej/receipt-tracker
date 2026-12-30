<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'

import { errorText, register } from '../api'
import AuthSheet from '../components/AuthSheet.vue'
import MessageBox from '../components/MessageBox.vue'
import TextField from '../components/TextField.vue'
import { t, type Text } from '../i18n'
import { signInNotice, signInUsername } from '../session'

const router = useRouter()
const username = ref('')
const password = ref('')
const errors = reactive<Record<'username' | 'password' | 'form', Text | null>>({
  username: null,
  password: null,
  form: null,
})
const busy = ref(false)

// The same rules as user-manager, which has the final say.
function usernameProblem(value: string): Text | null {
  if (!value) return (t) => t.register.usernameMissing
  if (/[^\p{L}\p{N}]/u.test(value)) return (t) => t.register.usernameCharacters
  if (!/^\p{L}/u.test(value)) return (t) => t.register.usernameStart
  const length = [...value].length
  return length < 2 || length > 14 ? (t) => t.register.usernameLength : null
}

function passwordProblem(value: string): Text | null {
  if (!value) return (t) => t.register.passwordMissing
  if (value.includes(' ')) return (t) => t.register.passwordSpaces
  const length = [...value].length
  return length < 6 || length > 63 ? (t) => t.register.passwordLength : null
}

async function submit(): Promise<void> {
  if (busy.value) return
  errors.form = null
  errors.username = usernameProblem(username.value)
  errors.password = passwordProblem(password.value)
  if (errors.username || errors.password) return

  busy.value = true
  try {
    await register(username.value, password.value)
    signInUsername.value = username.value
    signInNotice.value = (t) => t.login.accountReady
    await router.push({ name: 'login' })
  } catch (cause) {
    errors.form = errorText(cause)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AuthSheet :heading="t.register.heading" :intro="t.register.intro">
    <form class="mt-6 grid gap-4" novalidate @submit.prevent="submit">
      <MessageBox v-if="errors.form" tone="error">{{ errors.form(t) }}</MessageBox>
      <TextField
        v-model="username"
        :label="t.common.username"
        name="username"
        autocomplete="username"
        autocapitalize="none"
        spellcheck="false"
        :hint="t.register.usernameHint"
        :error="errors.username?.(t)"
      />
      <TextField
        v-model="password"
        :label="t.common.password"
        type="password"
        name="password"
        autocomplete="new-password"
        :hint="t.register.passwordHint"
        :error="errors.password?.(t)"
      />
      <button class="button-primary mt-2" :disabled="busy">
        {{ busy ? t.register.busy : t.register.submit }}
      </button>
    </form>
    <template #footer>
      {{ t.register.haveAccount }}
      <RouterLink :to="{ name: 'login' }" class="link">{{ t.register.signIn }}</RouterLink>
    </template>
  </AuthSheet>
</template>
