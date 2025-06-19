import { createRouter, createWebHistory } from 'vue-router'
import Root from '../components/Root.vue'
import Login from '../components/Login.vue'
import Register from '../components/Register.vue'
import About from '../components/About.vue'
import Home from '../components/Home.vue'

const routes = [
  { path: '/', component: Root },
  { path: '/login', component: Login },
  { path: '/register', component: Register },
  { path: '/about', component: About },
  { path: '/home', component: About }
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

export default router