// Transitloom Enterprise License: see the LICENSE file in this folder.
import { locale, t } from '../../i18n'
import { KeyRound, Pencil, Plus, LockKeyhole, UserCheck, UserX } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { AdminError, LicenseRequiredError, UnauthorizedError, type AdminApi, type AdminFeed, type PanelUserRow, type UserAccess, ROLES } from '../adminApi'
import { Modal, useConfirm } from '../Dialog'
import { LoadError } from '../LoadError'
import { RecordSearch } from '../TransitBrowser'
import { HistoryList } from './HistoryList'
import { LicenseNotice } from '../LicenseScreen'

type Props = { api: AdminApi; feeds: AdminFeed[]; canOpenLicense: boolean; onUnauthorized: () => void }
type Handover = { email: string; password: string }

function failureText(error: unknown) {
  return error instanceof AdminError ? error.message : t('The action could not be completed. Try again.')
}

export function UsersScreen({ api, feeds, canOpenLicense, onUnauthorized }: Props) {
  const [users, setUsers] = useState<PanelUserRow[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [editing, setEditing] = useState<PanelUserRow | 'new' | null>(null)
  const [handover, setHandover] = useState<Handover | null>(null)
  const [history, setHistory] = useState(false)
  const [query, setQuery] = useState('')
  const [licensed, setLicensed] = useState(true)
  const [busy, setBusy] = useState(false)
  const [generation, setGeneration] = useState(0)
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    let current = true
    api.users().then(
      (loaded) => {
        if (current) setUsers(loaded)
      },
      (failure) => {
        if (!current) return
        if (failure instanceof UnauthorizedError) onUnauthorized()
        else if (failure instanceof LicenseRequiredError) setLicensed(false)
        else setError(failureText(failure))
      },
    )
    return () => {
      current = false
    }
  }, [api, generation, onUnauthorized])

  async function act(action: () => Promise<void>) {
    setError(null)
    setBusy(true)
    try {
      await action()
      setGeneration((count) => count + 1)
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else setError(failureText(failure))
    } finally {
      setBusy(false)
    }
  }

  async function resetPassword(user: PanelUserRow) {
    const yes = await confirm({ title: t('Reset the password?'), body: t('A new password is created for {email}. The old one stops working and open sessions are closed.', { email: user.email }), action: t('Reset the password') })
    if (!yes) return
    void act(async () => {
      const { password } = await api.resetUserPassword(user.id)
      setHandover({ email: user.email, password })
    })
  }

  async function setDisabled(user: PanelUserRow, disabled: boolean) {
    const access = { role: user.role, feedNames: user.feedNames, disabled }
    const yes = disabled
      ? await confirm({ title: t('Close the account?'), body: t('{email} is signed out at once and cannot sign in. Their changes are not deleted, and you can reopen the account.', { email: user.email }), action: t('Close the account'), danger: true })
      : await confirm({ title: t('Reopen the account?'), body: t('{email} can sign in again with their old password.', { email: user.email }), action: t('Reopen the account') })
    if (yes) void act(() => api.changeUser(user.id, access))
  }

  if (!licensed) return (
    <section className="record-card history-empty">
      <LockKeyhole size={24} aria-hidden="true" />
      <h3>{t('Multiple users')}</h3>
      <p className="muted">{t('Manage roles, agency access and account history.')}</p>
      <LicenseNotice canOpenLicense={canOpenLicense} />
    </section>
  )
  if (!users) return error ? <LoadError message={error} retry={() => { setError(null); setGeneration(count => count + 1) }} /> : <p role="status" className="muted">{t('Loading…')}</p>

  const term = query.trim().toLocaleLowerCase(locale())
  const shown = users.filter(user => [user.email, t(ROLES[user.role]), ...user.feedNames]
    .some(value => value.toLocaleLowerCase(locale()).includes(term)))
  return (
    <div className="settings-stack">
      {dialog}
      {editing && (
        <UserForm
          user={editing === 'new' ? null : editing}
          api={api}
          feeds={feeds}
          canOpenLicense={canOpenLicense}
          onClose={() => setEditing(null)}
          onUnauthorized={onUnauthorized}
          onSaved={(created) => {
            setEditing(null)
            if (created) setHandover(created)
            setGeneration((count) => count + 1)
          }}
        />
      )}
      {handover && <PasswordHandover handover={handover} onClose={() => setHandover(null)} />}

      <div className="management-heading">
        <div className="segments" role="group" aria-label={t('Users')}>
          <button type="button" className={`segment ${!history ? 'selected' : ''}`} aria-pressed={!history} onClick={() => setHistory(false)}>{t('Users')} ({users.length})</button>
          <button type="button" className={`segment ${history ? 'selected' : ''}`} aria-pressed={history} onClick={() => setHistory(true)}>{t('Account history')}</button>
        </div>
        {!history && <button type="button" className="primary" disabled={busy} onClick={() => setEditing('new')}><Plus size={16} aria-hidden="true" />{t('Add a new user')}</button>}
      </div>
      {error && <p role="alert" className="form-error">{error}</p>}
      {history ? <HistoryList key={generation} api={api} canOpenLicense={canOpenLicense} onUnauthorized={onUnauthorized} /> : (
        <>
          <RecordSearch label={t('Search email, role or agency')} value={query} onChange={setQuery} />
          {shown.length === 0 && <p role="status" className="muted">{t('No matching users.')}</p>}
          <ul className="record-card account-list" aria-label={t('Users')}>
            {shown.map((user) => (
              <li key={user.id} className={`user-row ${user.disabled ? 'user-off' : ''}`}>
                <span className="avatar" aria-hidden="true">{user.email.charAt(0).toLocaleUpperCase(locale())}</span>
                <div className="user-main">
                  <p className="user-identity">
                    <strong className="user-email">{user.email}</strong>
                    {user.self && <span className="badge badge-edit">{t('You')}</span>}
                    {user.disabled && <span className="badge badge-bad">{t('Closed')}</span>}
                    {user.locked && <span className="badge badge-warning">{t('Temporarily locked')}</span>}
                  </p>
                  <p className="muted">{t(ROLES[user.role] ?? user.role)} · {user.role === 'admin' ? t('All data') : user.feedNames.join(', ')}</p>
                </div>
                {!user.self && (
                  <div className="card-actions">
                    <button type="button" disabled={busy} className="ghost" onClick={() => setEditing(user)}><Pencil size={16} aria-hidden="true" />{t('Edit')}</button>
                    <button type="button" disabled={busy} className="ghost" onClick={() => void resetPassword(user)}><KeyRound size={16} aria-hidden="true" />{t('Reset password')}</button>
                    {user.disabled
                      ? <button type="button" disabled={busy} className="ghost" onClick={() => void setDisabled(user, false)}><UserCheck size={16} aria-hidden="true" />{t('Reopen the account')}</button>
                      : <button type="button" disabled={busy} className="ghost danger" onClick={() => void setDisabled(user, true)}><UserX size={16} aria-hidden="true" />{t('Close the account')}</button>}
                  </div>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  )
}

function UserForm({ user, api, feeds, canOpenLicense, onClose, onSaved, onUnauthorized }: { user: PanelUserRow | null; api: AdminApi; feeds: AdminFeed[]; canOpenLicense: boolean; onClose: () => void; onSaved: (created: Handover | null) => void; onUnauthorized: () => void }) {
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<UserAccess['role']>(user?.role ?? 'editor')
  const [feedNames, setFeedNames] = useState(user?.feedNames ?? [])
  const [error, setError] = useState<string | null>(null)
  const [needsLicense, setNeedsLicense] = useState(false)
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    setNeedsLicense(false)
    try {
      if (user) {
        await api.changeUser(user.id, { role, feedNames, disabled: user.disabled })
        onSaved(null)
      } else {
        const { password } = await api.addUser({ email, role, feedNames })
        onSaved({ email: email.trim().toLowerCase(), password })
      }
    } catch (failure) {
      if (failure instanceof UnauthorizedError) onUnauthorized()
      else if (failure instanceof LicenseRequiredError) setNeedsLicense(true)
      else setError(failureText(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={user ? user.email : t('New user')} onClose={onClose}>
      <form onSubmit={submit}>
        {!user && <label className="field"><span>{t('Email')}</span><input type="email" value={email} required autoComplete="off" onChange={(event) => setEmail(event.target.value)} /></label>}
        <fieldset className="choice-group">
          <legend>{t('Role')}</legend>
          <label className="check-row"><input type="radio" name="role" checked={role === 'editor'} onChange={() => setRole('editor')} /><span><strong>{t(ROLES.editor)}</strong>{t(': corrects the chosen data, cannot publish.')}</span></label>
          <label className="check-row"><input type="radio" name="role" checked={role === 'admin'} onChange={() => setRole('admin')} /><span><strong>{t(ROLES.admin)}</strong>{t(': corrects all data, publishes, manages users.')}</span></label>
        </fieldset>
        {role === 'editor' && (
          <fieldset className="choice-group">
            <legend>{t('Data they can edit')}</legend>
            {feeds.length === 0 && <p className="muted">{t('No agencies yet.')}</p>}
            {feeds.map((feed) => (
              <label key={feed.id} className="check-row">
                <input type="checkbox" checked={feedNames.includes(feed.name)} onChange={(event) => setFeedNames(event.target.checked ? [...feedNames, feed.name] : feedNames.filter((name) => name !== feed.name))} />
                <span>{feed.name}</span>
              </label>
            ))}
          </fieldset>
        )}
        {needsLicense && <LicenseNotice canOpenLicense={canOpenLicense} />}
        {error && <p role="alert" className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="secondary" onClick={onClose}>{t('Cancel')}</button>
          <button type="submit" className="primary" disabled={busy || (role === 'editor' && !feedNames.length)}>{busy ? t('Saving…') : user ? t('Save') : t('Add the user')}</button>
        </div>
      </form>
    </Modal>
  )
}

/** The only time this password can be seen; a lost one means another reset. */
function PasswordHandover({ handover, onClose }: { handover: Handover; onClose: () => void }) {
  const [copied, setCopied] = useState<boolean | null>(null)

  return (
    <Modal title={t('Pass on the password')} onClose={onClose}>
      <p>{t('This password is for')}{' '}<strong>{handover.email}</strong>{' '}{t('and will not be shown again. Pass it on by a secure route, and ask them to change it at first sign-in.')}</p>
      <label className="field handover">
        <span>{t('Password')}</span>
        <input readOnly value={handover.password} onFocus={(event) => event.target.select()} />
      </label>
      {copied === false && <p role="alert" className="form-error">{t('Could not copy. Select the password and copy it by hand.')}</p>}
      <div className="modal-actions">
        <button
          type="button"
          className="secondary"
          onClick={() => navigator.clipboard ? void navigator.clipboard.writeText(handover.password).then(() => setCopied(true), () => setCopied(false)) : setCopied(false)}
        >
          {copied ? t('Copied') : t('Copy')}
        </button>
        <button type="button" className="primary" onClick={onClose}>{t('OK')}</button>
      </div>
    </Modal>
  )
}
