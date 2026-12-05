import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/inter'
import '@fontsource-variable/bricolage-grotesque'
import 'maplibre-gl/dist/maplibre-gl.css'
import '../styles.css'
import '../panel/panel.css'
import { SetupPage } from './SetupPage'

const TOKEN_KEY = 'transitloom-setup-token'

/** Takes the token out of the address bar, so that it stays out of the history, and keeps it for this tab only. */
function takeToken(): string | null {
  const fromLink = new URLSearchParams(window.location.search).get('token')
  if (fromLink !== null) {
    history.replaceState(null, '', window.location.pathname)
  }

  try {
    if (fromLink) sessionStorage.setItem(TOKEN_KEY, fromLink)
    return fromLink || sessionStorage.getItem(TOKEN_KEY)
  } catch {
    return fromLink || null
  }
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <SetupPage token={takeToken()} />
  </StrictMode>,
)
