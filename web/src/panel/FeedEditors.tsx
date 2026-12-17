import { t } from '../i18n'
import { useState } from 'react'
import { AdminError, UnauthorizedError, type AdminApi } from './adminApi'

export type EditorProps = {
  api: AdminApi
  feedId: string
  onChanged: () => void
  onUnauthorized: () => void
}

export function useRunner(onUnauthorized: () => void) {
  const [message, setMessage] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  async function run(action: () => Promise<void>, success?: string) {
    setBusy(true)
    setMessage(null)
    try {
      await action()
      if (success) setMessage({ kind: 'ok', text: success })
    } catch (error) {
      if (error instanceof UnauthorizedError) onUnauthorized()
      else setMessage({ kind: 'error', text: error instanceof AdminError ? error.message : t('The action could not be completed. Try again.') })
    } finally {
      setBusy(false)
    }
  }

  return { message, setMessage, busy, run }
}

export function Feedback({ message }: { message: { kind: 'ok' | 'error'; text: string } | null }) {
  if (!message) return null
  return <p role={message.kind === 'error' ? 'alert' : 'status'} className={message.kind === 'error' ? 'form-error' : 'form-ok'}>{message.text}</p>
}

export async function readText(file: File) {
  const bytes = await file.arrayBuffer()
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    // Excel's plain "CSV" on Turkish Windows is not UTF-8.
    return new TextDecoder('windows-1254').decode(bytes)
  }
}
