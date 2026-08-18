/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      // jackdaw serve (cmd/jackdaw's HTTP API) runs on :8080 by default;
      // proxying keeps the dev server same-origin so no CORS/env-var
      // wiring is needed for local development (see docs/getting-started.md).
      '/api': 'http://localhost:8080',
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/setupTests.ts'],
    globals: true,
  },
})
