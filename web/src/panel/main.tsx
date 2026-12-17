import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/inter'
import '@fontsource-variable/bricolage-grotesque'
import 'maplibre-gl/dist/maplibre-gl.css'
import '../styles.css'
import './panel.css'
import './quality.css'
import './transit.css'
import './stops-calendar.css'
import './live-history.css'
import './management.css'
import { PanelApp } from './PanelApp'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <PanelApp />
  </StrictMode>,
)
