import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/inter'
import '@fontsource-variable/bricolage-grotesque'
import '../styles.css'
import '../public.css'
import './site.css'
import { SitePage } from './SitePage'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <SitePage />
  </StrictMode>,
)
