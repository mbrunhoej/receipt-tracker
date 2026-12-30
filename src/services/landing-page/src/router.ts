import { createRouter, createWebHistory } from 'vue-router'

import { findLanguage, languages, preferredLanguage, showLanguage, t, type Language } from './i18n'
import { hasToken } from './session'
import HomeView from './views/HomeView.vue'
import LoginView from './views/LoginView.vue'
import RegisterView from './views/RegisterView.vue'

const pages = { login: LoginView, register: RegisterView, home: HomeView }
type Page = keyof typeof pages
const pageNames = Object.keys(pages) as Page[]

function address(page: Page, language: Language) {
  return { name: page, params: { language } }
}

// Every page has an address in each language, such as /en/home and /da/home. They share one route, so
// switching language keeps the page as it is, with everything typed into it.
const router = createRouter({
  history: createWebHistory(),
  routes: [
    ...pageNames.map((name) => ({
      path: `/:language(${languages.join('|')})/${name}`,
      name,
      component: pages[name],
    })),
    {
      path: `/:language(${languages.join('|')})/:unknown(.*)*`,
      redirect: (to) => address('home', findLanguage(String(to.params.language))!),
    },
    // Addresses without a language, such as old bookmarks.
    ...pageNames.map((name) => ({
      path: `/${name}`,
      redirect: () => address(name, preferredLanguage()),
    })),
    { path: '/:unknown(.*)*', redirect: () => address('home', preferredLanguage()) },
  ],
})

// For the token, this only checks that one exists. The services decide whether it is valid, and
// HomeView comes back here when they reject it.
router.beforeEach((to) => {
  const code = String(to.params.language)
  const language = findLanguage(code)!
  if (to.name === 'home' && !hasToken()) return address('login', language)
  if (to.name !== 'home' && hasToken()) return address('home', language)
  // The router ignores case, so /DA/home gets here too.
  if (code !== language) {
    return { ...address(to.name as Page, language), query: to.query, hash: to.hash, replace: true }
  }
})

router.afterEach((to, _from, failure) => {
  if (failure) return
  showLanguage(to.params.language as Language)
  document.title = `${t.value.titles[to.name as Page]} · ${t.value.app.name}`
})

export default router
