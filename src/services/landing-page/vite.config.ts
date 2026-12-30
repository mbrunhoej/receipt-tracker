import tailwindcss from '@tailwindcss/vite'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  server: {
    // `npm run dev` sends API calls to the local nginx, which `make run-solution` starts.
    proxy: { '/api': 'http://localhost:8080' },
  },
})
