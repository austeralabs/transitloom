import { useState, type FormEvent } from 'react'
import { t } from '../i18n'
import { AdminError, UnauthorizedError, type AdminApi, type AdminFeed } from './adminApi'
import { useFormClose } from './useLeaveWarning'
import { Modal } from './Dialog'
import { AgencyAddressFields, browserTimeZone } from './AgencyForm'
import { FileField } from './FileField'

type Props = { api: AdminApi; onAdded: (feed: AdminFeed) => void; onClose: () => void; onUnauthorized: () => void }

export function AddFeedForm({ api, onAdded, onClose, onUnauthorized }: Props) {
  const [name, setName] = useState('')
  const [source, setSource] = useState<'url' | 'file' | 'blank'>('url')
  const [url, setUrl] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [agencyUrl, setAgencyUrl] = useState('')
  const [initialZone] = useState(browserTimeZone)
  const [timeZone, setTimeZone] = useState(initialZone)
  const { close, dialog } = useFormClose(!!(name || url || file || agencyUrl || timeZone !== initialZone), onClose)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (source === 'file' && !file) return
    setBusy(true)
    setError(null)
    try {
      onAdded(source === 'file' ? await api.addFeedFromFile(name, file!) : source === 'blank' ? await api.addBlankFeed(name, agencyUrl, timeZone) : await api.addFeedFromAddress(name, url))
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failure instanceof AdminError ? failure.message : t('The action could not be completed. Try again.'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={t('Add agency')} onClose={close}>
      {dialog}
      <form onSubmit={submit}>
        <label className="field"><span>{t('Organization name')}</span><input value={name} required maxLength={200} autoComplete="off" onChange={(event) => setName(event.target.value)} /></label>
        <fieldset className="choice-group">
          <legend>{t('Where should the data come from?')}</legend>
          <label className="check-row"><input type="radio" name="source" checked={source === 'url'} onChange={() => setSource('url')} /><span><strong>{t('Address')}</strong>{t(': new versions are checked from this address every night.')}</span></label>
          <label className="check-row"><input type="radio" name="source" checked={source === 'file'} onChange={() => setSource('file')} /><span><strong>{t('File')}</strong>{t(': new versions do not arrive by themselves; corrections are made in the panel.')}</span></label>
          <label className="check-row"><input type="radio" name="source" checked={source === 'blank'} onChange={() => setSource('blank')} /><span><strong>{t('Start empty')}</strong>{t(': you enter the lines in the panel.')}</span></label>
        </fieldset>
        {source === 'file' && <FileField label={t('GTFS file (ZIP)')} name="gtfs" accept=".zip,application/zip" required onChoose={setFile} />}
        {source === 'url' && <label className="field"><span>{t('GTFS address')}</span><input type="url" value={url} required placeholder="https://" autoComplete="off" onChange={(event) => setUrl(event.target.value)} /></label>}
        {source === 'blank' && <AgencyAddressFields url={agencyUrl} timeZone={timeZone} onUrl={setAgencyUrl} onTimeZone={setTimeZone} />}
        <p className="muted">{t('The data is checked, which can take a few minutes. If there are problems you can open the agency and correct them. Publish afterwards so it reaches riders.')}</p>
        {error && <p role="alert" className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="secondary" onClick={close}>{t('Cancel')}</button>
          <button type="submit" className="primary" disabled={busy}>{busy ? t('Checking…') : t('Add agency')}</button>
        </div>
      </form>
    </Modal>
  )
}
