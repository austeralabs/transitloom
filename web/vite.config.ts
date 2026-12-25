import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv, type ProxyOptions } from 'vite'

export default defineConfig(({ mode }) => {
  // No VITE_ prefix: these stay on the server and never reach the browser's bundle.
  const env = loadEnv(mode, process.cwd(), 'TRANSITLOOM_')
  // shortcut: the key is added by Vite's own server, a deployed site needs its own server-side proxy.
  const proxy: Record<string, ProxyOptions> = {
    '/v1': {
      target: env.TRANSITLOOM_API_URL ?? 'http://127.0.0.1:5090',
      configure(server) {
        // The API prioritizes keys over sessions. A local demo key must never override the panel's city.
        server.on('proxyReq', (outgoing, request) => {
          const signedIn = /(?:^|;\s*)transitloom_session=/.test(request.headers.cookie ?? '')
          if (!signedIn && env.TRANSITLOOM_API_KEY) outgoing.setHeader('X-Api-Key', env.TRANSITLOOM_API_KEY)
        })
      },
    },
    // The panel signs in with its own session cookie, so nothing is added here.
    '/admin': { target: env.TRANSITLOOM_API_URL ?? 'http://127.0.0.1:5090' },
    '/setup/': { target: env.TRANSITLOOM_API_URL ?? 'http://127.0.0.1:5090' },
  }
  return {
    plugins: [
      react(),
      {
        // The build writes a page per report and language (prerender.mjs); here reports.html stands in for them.
        name: 'report-pages',
        configureServer(server) {
          server.middlewares.use((request, _, next) => {
            request.url = request.url?.replace(/^(\/tr)?\/reports(\/\w+)?\.html/, '/reports.html')
            next()
          })
        },
      },
    ],
    worker: { format: 'es' },
    build: {
      rolldownOptions: { input: ['index.html', 'panel.html', 'setup.html', 'docs.html', 'site.html', 'reports.html'] },
    },
    server: { proxy },
    preview: { proxy },
  }
})
