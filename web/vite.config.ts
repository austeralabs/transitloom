import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv } from 'vite'

export default defineConfig(({ mode }) => {
  // No VITE_ prefix: these stay on the server and never reach the browser's bundle.
  const env = loadEnv(mode, process.cwd(), 'TRANSITLOOM_')
  // shortcut: the key is added by Vite's own server, a deployed site needs its own server-side proxy.
  const proxy = {
    '/v1': {
      target: env.TRANSITLOOM_API_URL ?? 'http://127.0.0.1:5090',
      headers: { 'X-Api-Key': env.TRANSITLOOM_API_KEY ?? '' },
    },
    // The panel signs in with its own session cookie, so nothing is added here.
    '/admin': { target: env.TRANSITLOOM_API_URL ?? 'http://127.0.0.1:5090' },
    '/setup/': { target: env.TRANSITLOOM_API_URL ?? 'http://127.0.0.1:5090' },
  }
  return {
    plugins: [react()],
    worker: { format: 'es' },
    build: {
      rolldownOptions: { input: ['index.html', 'panel.html', 'setup.html', 'docs.html', 'site.html'] },
    },
    server: { proxy },
    preview: { proxy },
  }
})
