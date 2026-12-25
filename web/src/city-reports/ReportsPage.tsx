import { useEffect } from 'react'
import { ArrowLeft, ArrowUpRight } from 'lucide-react'
import { REPOSITORY } from '../docs/DocsHeader'
import { addressIn, locale, t, useLang } from '../i18n'
import { Logo } from '../Logo'
import { Preferences } from '../Preferences'
import { reports } from './content'

const day = (date: string) => new Date(date).toLocaleDateString(locale(), { dateStyle: 'long', timeZone: 'UTC' })

/** The report with this id, or the list of all reports without one. */
export function ReportsPage({ id }: { id?: string }) {
  const lang = useLang()
  const report = reports.find((item) => item.id === id)
  const text = report?.text[lang]
  const title = text?.title ?? t('Transit data health reports')

  useEffect(() => {
    document.title = `${title} · Transitloom`
  }, [title])

  return (
    <div className="site">
      <a className="skip-link" href="#main-content">{t('Skip to content')}</a>
      <header className="site-header">
        <div className="site-wrap">
          <a className="wordmark" href="/"><Logo size={32} />Transitloom</a>
          <div className="site-tools">
            <a href="/docs.html">{t('Docs')}</a>
            <a className="header-source" href={REPOSITORY}>GitHub <ArrowUpRight size={14} aria-hidden="true" /></a>
            <Preferences otherAddress={addressIn(lang === 'tr' ? 'en' : 'tr', report ? `/reports/${report.id}.html` : '/reports.html')} />
          </div>
        </div>
      </header>
      <main className="site-wrap docs-article reports" id="main-content">
        {report && <a className="text-link" href={addressIn(lang, '/reports.html')}><ArrowLeft size={16} aria-hidden="true" />{t('All reports')}</a>}
        <header className="report-head">
          <p className="section-kicker"><span aria-hidden="true" />{report ? t('Timetable data health report') : t('Open transit data')}</p>
          <h1>{title}</h1>
          {report && text && <p>{t('Checked on {date}', { date: day(report.checked) })} · {t('Publisher:')} {text.publisher}</p>}
          {!report && <p>{t('We check the timetable data that cities publish openly and write down what is good, what affects riders and what only the publisher can fix.')}</p>}
          <p>{t('Transitloom runs these checks on public data. The publishers are not its customers and did not take part.')}</p>
        </header>
        {text ? (
          <>
            <section className="docs-section report-short"><h2>{t('In short')}</h2>{text.short}</section>
            {text.body}
          </>
        ) : (
          <ul className="report-list">
            {reports.map((item) => (
              <li key={item.id}>
                <a href={addressIn(lang, `/reports/${item.id}.html`)}>
                  <h2>{item.text[lang].title}</h2>
                  <p>{item.text[lang].result}</p>
                  <small>{t('Checked on {date}', { date: day(item.checked) })}</small>
                </a>
              </li>
            ))}
          </ul>
        )}
      </main>
    </div>
  )
}
