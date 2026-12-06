import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', '')
  // The proxy server address used by `npm run dev`.
  const target = env.ONEHUB_SERVER || 'http://127.0.0.1:8317'

  return {
    base: '/ui/',
    plugins: [react()],
    build: {
      // Output straight into the Go package that embeds the console.
      outDir: '../internal/onehubui/dist',
      emptyOutDir: true,
      chunkSizeWarningLimit: 600,
    },
    server: {
      port: 5173,
      proxy: {
        '/v8': target,
        '/v1': target,
        '/healthz': target,
      },
    },
  }
})
