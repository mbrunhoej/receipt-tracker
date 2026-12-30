<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'

import { register } from '../api'
import AuthSheet from '../components/AuthSheet.vue'
import MessageBox from '../components/MessageBox.vue'
import TextField from '../components/TextField.vue'
import { signInNotice, signInUsername } from '../session'

const router = useRouter()
const username = ref('')
const password = ref('')
const errors = reactive({ username: '', password: '', form: '' })
const busy = ref(false)

// The same rules as user-manager, which has the final say.
function usernameProblem(value: string): string {
  if (!value) return 'Choose a username.'
  if (/[^\p{L}\p{N}]/u.test(value)) return 'Use only letters and numbers.'
  if (!/^\p{L}/u.test(value)) return 'Start with a letter.'
  const length = [...value].length
  return length < 2 || length > 14 ? 'Use 2 to 14 characters.' : ''
}

function passwordProblem(value: string): string {
  if (!value) return 'Choose a password.'
  if (value.includes(' ')) return 'Leave out spaces.'
  const length = [...value].length
  return length < 6 || length > 63 ? 'Use 6 to 63 characters.' : ''
}

async function submit(): Promise<void> {
  if (busy.value) return
  errors.form = ''
  errors.username = usernameProblem(username.value)
  errors.password = passwordProblem(password.value)
  if (errors.username || errors.password) return

  busy.value = true
  try {
    await register(username.value, password.value)
    signInUsername.value = username.value
    signInNotice.value = 'Your account is ready. Sign in to start.'
    await router.push('/login')
  } catch (cause) {
    errors.form = (cause as Error).message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AuthSheet heading="Create an account" intro="Keep receipts and their deadlines in one place.">
    <form class="mt-6 grid gap-4" novalidate @submit.prevent="submit">
      <MessageBox v-if="errors.form" tone="error">{{ errors.form }}</MessageBox>
      <TextField
        v-model="username"
        label="Username"
        name="username"
        autocomplete="username"
        autocapitalize="none"
        spellcheck="false"
        hint="2 to 14 letters or numbers, starting with a letter."
        :error="errors.username"
      />
      <TextField
        v-model="password"
        label="Password"
        type="password"
        name="password"
        autocomplete="new-password"
        hint="At least 6 characters, without spaces."
        :error="errors.password"
      />
      <button class="button-primary mt-2" :disabled="busy">
        {{ busy ? 'Creating account…' : 'Create account' }}
      </button>
    </form>
    <template #footer>
      Already have an account? <RouterLink to="/login" class="link">Sign in</RouterLink>
    </template>
  </AuthSheet>
</template>
