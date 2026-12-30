import { createRouter, createWebHistory } from 'vue-router'

import { hasToken } from './session'
import HomeView from './views/HomeView.vue'
import LoginView from './views/LoginView.vue'
import RegisterView from './views/RegisterView.vue'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', component: LoginView, meta: { title: 'Sign in' } },
    { path: '/register', component: RegisterView, meta: { title: 'Create account' } },
    { path: '/home', component: HomeView, meta: { title: 'Receipts' } },
    { path: '/:unknown(.*)*', redirect: '/home' },
  ],
})

// This only checks that a token exists. The services decide whether it is valid, and HomeView
// comes back here when they reject it.
router.beforeEach((to) => {
  if (to.path === '/home' && !hasToken()) return '/login'
  if (to.path !== '/home' && hasToken()) return '/home'
})

router.afterEach((to) => {
  document.title = `${to.meta.title} · Receipt Tracker`
})

export default router
