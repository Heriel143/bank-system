/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// In development the portal calls /v1 on its own origin, and Vite passes it
// on to the gateway. Set VITE_API_URL to call the gateway directly instead.
const gateway = process.env.GATEWAY_URL ?? 'http://localhost:8090'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: { '/v1': { target: gateway, changeOrigin: false } },
  },
  // Ant Design and React make one large shared chunk; pages load on their own.
  build: { chunkSizeWarningLimit: 1200 },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    css: false,
  },
})
