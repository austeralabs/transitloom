import { Check, Copy } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '../i18n'

/** A command with its copy button. The text stays selectable, as a browser may refuse the clipboard. */
export function Command({ children }: { children: string }) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle')
  const timeout = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  useEffect(() => () => clearTimeout(timeout.current), [])

  async function copy() {
    clearTimeout(timeout.current)
    try {
      await navigator.clipboard.writeText(children)
      setStatus('copied')
    } catch {
      setStatus('failed')
    }
    timeout.current = setTimeout(() => setStatus('idle'), 2500)
  }

  return (
    <div className="command">
      <pre><code>{children}</code></pre>
      <button type="button" onClick={copy}>
        {status === 'copied' ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />}
        {status === 'copied' ? t('Copied') : t('Copy')}
      </button>
      <span className="command-feedback" role="status">{status === 'copied' ? t('Copied') : status === 'failed' ? t('Could not copy. Select the command to copy it manually.') : ''}</span>
    </div>
  )
}

/** The install and restore files, from the repository, so a command works whichever site shows it. */
export const DEPLOY_URL = 'https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy'
export const installCommand = () => `curl -fsSL ${DEPLOY_URL}/install.sh | sudo bash`
