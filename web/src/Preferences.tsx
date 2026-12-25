import { Moon, Sun } from 'lucide-react'
import { flushSync } from 'react-dom'
import { rememberLang, setLang, t, useLang, type Lang } from './i18n'
import { toggleTheme, useTheme } from './theme'

/** Texts differ in length between languages, so what is being read is held at its place on the screen while they change. */
function changeLanguage(next: Lang) {
  const reading = document.elementFromPoint(window.innerWidth / 2, window.innerHeight * 0.4)
  const before = reading?.getBoundingClientRect().top
  flushSync(() => setLang(next))
  if (reading && before !== undefined) window.scrollBy({ top: reading.getBoundingClientRect().top - before, behavior: 'instant' })
}

/** The language and theme switches every surface carries; each choice is remembered in this browser. A page with an address per language passes the other one, and the switch leads there. */
export function Preferences({ otherAddress }: { otherAddress?: string }) {
  const lang = useLang()
  const theme = useTheme()
  const other = lang === 'tr' ? 'en' : 'tr'
  const label = { className: 'preference', lang: other, 'aria-label': other === 'en' ? 'Switch to English' : 'Türkçeye geç', children: other.toUpperCase() }
  return (
    <div className="preferences">
      {otherAddress ? <a {...label} href={otherAddress} hrefLang={other} onClick={() => rememberLang(other)} /> : <button {...label} type="button" onClick={() => changeLanguage(other)} />}
      <button type="button" className="preference" aria-label={theme === 'dark' ? t('Switch to light theme') : t('Switch to dark theme')} onClick={toggleTheme}>
        {theme === 'dark' ? <Sun size={16} aria-hidden="true" /> : <Moon size={16} aria-hidden="true" />}
      </button>
    </div>
  )
}
