import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/inter'
import '@fontsource-variable/bricolage-grotesque'
import '../styles.css'
import '../public.css'
import '../docs/docs.css'
import './reports.css'
import { showLang } from '../i18n'
import { ReportsPage } from './ReportsPage'

// The address decides the language here, whatever this browser remembers for the other pages.
const [, turkish, id] = /^(\/tr)?\/reports(?:\/(\w+))?\.html$/.exec(window.location.pathname) ?? []
showLang(turkish ? 'tr' : 'en')

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ReportsPage id={id} />
  </StrictMode>,
)
