import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const backend = 'http://localhost:8080'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  // The Go binary embeds this folder (server/internal/webui).
  build: { outDir: '../server/internal/webui/dist', emptyOutDir: true },
  server: { proxy: { '/api': backend, '/stream': backend, '/dav': backend } },
})
