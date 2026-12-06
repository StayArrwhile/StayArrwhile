/// <reference types="vitest/config" />
import { fileURLToPath, URL } from 'node:url'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vite'

const api = process.env.STAYARR_API ?? 'http://127.0.0.1:6262'

export default defineConfig({
  // Relative asset URLs: the Go server injects <base href> so the app works
  // under any URL base.
  base: './',
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
      '@fixtures': fileURLToPath(new URL('../testdata/fixtures', import.meta.url)),
      '@testdata': fileURLToPath(new URL('../testdata', import.meta.url)),
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    fs: { allow: ['..'] },
    proxy: {
      // changeOrigin stays false so the Host/Origin check (CSRF) sees the
      // Vite origin on both headers.
      '/api': { target: api, changeOrigin: false, ws: false },
    },
  },
  build: {
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
    sourcemap: false,
    chunkSizeWarningLimit: 900,
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    css: false,
    // stillRunning names the tests still running when CI's time limit
    // stops a run that hangs (src/test/stillRunning.ts). Naming reporters
    // replaces vitest's defaults, so the GitHub Actions one (a failing
    // test as an annotation) is named again on GitHub's runners.
    reporters: [
      'default',
      './src/test/stillRunning.ts',
      ...(process.env.GITHUB_ACTIONS === 'true' ? ['github-actions'] : []),
    ],
  },
})
