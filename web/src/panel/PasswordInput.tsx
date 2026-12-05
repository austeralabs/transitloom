import { Eye, EyeOff } from 'lucide-react'
import { useState, type InputHTMLAttributes } from 'react'
import { t } from '../i18n'

/** A password input with a button that shows what was typed, as long new passwords are easy to mistype. */
export function PasswordInput(props: Omit<InputHTMLAttributes<HTMLInputElement>, 'type'>) {
  const [shown, setShown] = useState(false)
  return (
    <span className="password-input">
      <input {...props} type={shown ? 'text' : 'password'} />
      <button type="button" className="icon-button" aria-label={shown ? t('Hide password') : t('Show password')} aria-pressed={shown} onClick={() => setShown(!shown)}>
        {shown ? <EyeOff size={18} aria-hidden="true" /> : <Eye size={18} aria-hidden="true" />}
      </button>
    </span>
  )
}
