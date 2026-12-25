import { useEffect } from 'react'
import { ArrowUpRight, BookOpen, Code2, Database, GitPullRequest, Radio, Server, ShieldCheck, Terminal } from 'lucide-react'
import { Command, installCommand } from '../docs/Command'
import { msg, t, useLang } from '../i18n'
import { Logo } from '../Logo'
import { Preferences } from '../Preferences'
import { DataPathScene } from './DataPathScene'
import { RouteDemo } from './RouteDemo'
import { TransitObservatory } from './TransitObservatory'

const GITHUB = 'https://github.com/austeralabs/transitloom'
const CONTACT_EMAIL = 'support@transitloom.com'

const guides = [
  { icon: Server, title: msg('Self-hosting'), detail: msg('Set up your server, connect your first feed and publish it.'), link: '/docs.html#install' },
  { icon: Database, title: msg('Manage transit data'), detail: msg('Work with stops, routes, schedules and live vehicle updates.'), link: '/docs.html#data-panel' },
  { icon: Code2, title: msg('API reference'), detail: msg('Explore city info, place search and trip planning requests.'), link: '/docs.html#api' },
]

const coreFeatures = [
  msg('Publishing GTFS and GTFS-RT'),
  msg('Nightly refresh of agency data'),
  msg('Editing in the panel and the route preview'),
  msg('The API with keys'),
  msg('Nightly backups and updates from the panel'),
]
const licenseFeatures = [
  msg('More than one panel user'),
  msg('Publish approval between agency editors and city administrators'),
  msg('Data and account history'),
  msg('More than one city on a server'),
]

export function SitePage() {
  const lang = useLang()

  useEffect(() => {
    document.title = `Transitloom · ${t('Open-source transit data platform')}`
  }, [lang])

  return (
    <div className="site landing" id="top">
      <a className="skip-link" href="#main-content">{t('Skip to content')}</a>
      <header className="site-header">
        <div className="site-wrap">
          <a className="wordmark" href="#top"><Logo size={32} />Transitloom</a>
          <nav className="site-nav" aria-label={t('Site')}>
            <a href="#how-it-works">{t('How it works')}</a>
            <a href="#observatory">{t('Scorecard')}</a>
            <a href="/docs.html">{t('Docs')}</a>
            <a href="#community">{t('Community')}</a>
            <a href="#license">{t('License')}</a>
          </nav>
          <div className="site-tools">
            <a className="header-source" href={GITHUB}>GitHub <ArrowUpRight size={14} aria-hidden="true" /></a>
            <Preferences />
          </div>
        </div>
      </header>
      <main id="main-content">
        <TransitObservatory>
          <p className="section-kicker"><span aria-hidden="true" />{t('Open-source transit data platform')}</p>
          <h1>{t('Your city’s transit data in one place,')} <em>{t('in the format Google Maps and Moovit read.')}</em></h1>
          <p className="lede">{t('Bring your city’s routes, stops and schedules together. Check and publish GTFS and live updates for Google Maps, Moovit and other rider apps from your own server.')}</p>
          <div className="hero-actions">
            <a className="site-button site-button-primary" href="/docs.html#install"><BookOpen size={18} aria-hidden="true" />{t('Get started')}</a>
            <a className="site-button" href={GITHUB}><Code2 size={19} aria-hidden="true" />{t('View source')}</a>
          </div>
          <a className="hero-license" href={`${GITHUB}/blob/main/LICENSE`}><ShieldCheck size={16} aria-hidden="true" />{t('Core licensed under AGPL-3.0')}</a>
        </TransitObservatory>

        <div className="standards">
          <div className="site-wrap standards-grid">
            <a href="#how-it-works"><Database aria-hidden="true" /><span><strong>GTFS</strong><small>{t('Routes, stops and schedules')}</small></span></a>
            <a href="/docs.html#realtime-data"><Radio aria-hidden="true" /><span><strong>GTFS-Realtime</strong><small>{t('Vehicle positions and service alerts')}</small></span></a>
            <a href="/docs.html#api"><Code2 aria-hidden="true" /><span><strong>{t('Routing API')}</strong><small>{t('Trip planning and place search')}</small></span></a>
            <a href="/docs.html#install"><Server aria-hidden="true" /><span><strong>{t('Self-hosted')}</strong><small>{t('Run on your own server')}</small></span></a>
          </div>
        </div>

        <DataPathScene />

        <section className="site-section preview-section">
          <div className="site-wrap preview-grid">
            <div>
              <p className="section-kicker"><span aria-hidden="true" />{t('Route preview')}</p>
              <h2>{t('Check the trips your riders see.')}</h2>
              <p>{t('The route preview in the panel plans trips on your published data.')}</p>
            </div>
            <RouteDemo />
          </div>
        </section>

        <section className="site-section guides-section" id="guides">
          <div className="site-wrap">
            <div className="section-heading">
              <div><p className="section-kicker"><span aria-hidden="true" />{t('Documentation')}</p><h2>{t('Find your starting point.')}</h2></div>
              <a className="text-link" href="/docs.html">{t('Browse all docs')} <ArrowUpRight size={17} aria-hidden="true" /></a>
            </div>
            <div className="guide-grid">
              {guides.map(({ icon: Icon, title, detail, link }) => (
                <a className="guide-card" key={title} href={link}>
                  <span className="guide-icon"><Icon size={22} aria-hidden="true" /></span><ArrowUpRight className="guide-arrow" size={18} aria-hidden="true" />
                  <h3>{t(title)}</h3><p>{t(detail)}</p>
                </a>
              ))}
            </div>
          </div>
        </section>

        <section className="site-section community-section" id="community">
          <div className="site-wrap community-grid">
            <div>
              <p className="section-kicker"><span aria-hidden="true" />{t('Open source')}</p>
              <h2>{t('Help put more transit on the map.')}</h2>
              <p>{t('Share a GTFS feed that exposed a bug, improve a translation, or help make the installation guide clearer. Transitloom is built in the open.')}</p>
              <div className="hero-actions">
                <a className="site-button site-button-primary" href={`${GITHUB}/blob/main/CONTRIBUTING.md`}><GitPullRequest size={17} aria-hidden="true" />{t('Contribution guide')}</a>
                <a className="site-button" href={`${GITHUB}/issues`}>{t('Browse issues')}</a>
              </div>
            </div>
            <div className="install-card">
              <p className="install-label"><Terminal size={18} aria-hidden="true" />{t('Install on your own server')}</p>
              <Command>{installCommand()}</Command>
              <p className="install-note">{t('The installer uses published releases. Check the release notes before running it.')}</p>
              <a className="text-link" href={`${GITHUB}/releases`}>{t('Release notes on GitHub')} <ArrowUpRight size={16} aria-hidden="true" /></a>
            </div>
          </div>
        </section>

        <section className="site-section license-section" id="license">
          <div className="site-wrap">
            <p className="section-kicker"><span aria-hidden="true" />{t('License')}</p>
            <h2>{t('Free to run, licensed when your team grows.')}</h2>
            <div className="pricing">
              <div>
                <h3>{t('Open source')}</h3>
                <p>{t('Everything a city needs to publish its data.')}</p>
                <ul>{coreFeatures.map((feature) => <li key={feature}>{t(feature)}</li>)}</ul>
                <a className="site-button" href="/docs.html#install">{t('Read the install guide')}</a>
              </div>
              <div>
                <h3>{t('Transitloom license')}</h3>
                <p>{t('For agencies where a team works together.')}</p>
                <ul>{licenseFeatures.map((feature) => <li key={feature}>{t(feature)}</li>)}</ul>
                <a className="site-button" href={`mailto:${CONTACT_EMAIL}`}>{t('Contact us for pricing')}</a>
              </div>
            </div>
            <p className="license-note">{t('An expired license keeps everything open for 14 more days. Publishing and the feed addresses never depend on a license.')}</p>
            <p className="license-contact">{t('Want to see it with your own city’s data?')} <a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a></p>
          </div>
        </section>
      </main>
      <footer className="site-footer" id="contact">
        <div className="site-wrap">
          <a className="wordmark" href="#top"><Logo size={29} />Transitloom</a>
          <p>{t('Made by AusteraLabs')}</p>
          <nav aria-label={t('Project links')}>
            <a href="/docs.html">{t('Docs')}</a>
            <a href={GITHUB}>GitHub</a>
            <a href={`mailto:${CONTACT_EMAIL}`}>{t('Contact us')}</a>
          </nav>
        </div>
      </footer>
    </div>
  )
}
