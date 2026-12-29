import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// Dev proxy points at the Go server on :8080. In production the Go server
// serves web/dist directly, so every request stays same-origin.
const backend = 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    host: '0.0.0.0',
    port: 3000,
    proxy: {
      '/api': backend,
      '/dns-query': backend,
      '/install.sh': backend,
      '/install.ps1': backend,
      '/client': backend,
    },
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
  },
})
