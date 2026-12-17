import { CircleAlert, RefreshCw } from 'lucide-react'
import { t } from '../i18n'

/** Retry the failed read in place, without resubmitting edits or resetting the rest of the screen. */
export function LoadError({ message, retry }: { message: string; retry: () => void }) {
  return (
    <div className="load-error">
      <p role="alert"><CircleAlert size={17} aria-hidden="true" />{message}</p>
      <button type="button" className="secondary" onClick={retry}>
        <RefreshCw size={16} aria-hidden="true" />{t('Try again')}
      </button>
    </div>
  )
}
