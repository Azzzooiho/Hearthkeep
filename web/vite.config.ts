// SPDX-License-Identifier: AGPL-3.0-or-later
import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// In development, run `make dev` (Go panel on :8420) and `npm run dev`;
// Vite proxies API and health calls to the Go server.
const target = process.env.HEARTHKEEP_DEV_API ?? 'http://127.0.0.1:8420'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    proxy: {
      '/api': { target, ws: true, changeOrigin: false },
      '/healthz': target,
      '/readyz': target,
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    // join.html is the public join page. The server reads the manifest to
    // know which files that page needs, and gives out no others with it.
    manifest: true,
    rolldownOptions: { input: ['index.html', 'join.html'] },
    chunkSizeWarningLimit: 800,
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    css: false,
  },
})
