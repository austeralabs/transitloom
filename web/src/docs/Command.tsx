import { useState } from 'react'
import { t } from '../i18n'

/** A command with its copy button. The text stays selectable, as a browser may refuse the clipboard. */
export function Command({ children }: { children: string }) {
  const [copied, setCopied] = useState(false)

  async function copy() {
    try {
      await navigator.clipboard.writeText(children)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div className="command">
      <pre><code>{children}</code></pre>
      <button type="button" className="ghost" onClick={copy}>{copied ? t('Copied') : t('Copy')}</button>
    </div>
  )
}
