import { t } from '../i18n'
import { useEffect, useId, useRef, useState, type ReactNode } from 'react'

/** A modal built on the platform's dialog, which already traps focus and closes on Escape. */
export function Modal({ title, wide, onClose, children }: { title: string; wide?: boolean; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()

  useEffect(() => {
    if (!ref.current?.open) ref.current?.showModal()
  }, [])

  return (
    <dialog ref={ref} className={wide ? 'modal modal-wide' : 'modal'} aria-labelledby={titleId} onClose={onClose}>
      <h2 id={titleId}>{title}</h2>
      {children}
    </dialog>
  )
}

type Question = { title: string; body: string; action: string; danger?: boolean }

/** Promise-based replacement for window.confirm, so the question and its buttons can name the action. */
export function useConfirm() {
  const [asked, setAsked] = useState<(Question & { answer: (yes: boolean) => void }) | null>(null)

  function confirm(question: Question) {
    return new Promise<boolean>((resolve) => setAsked({ ...question, answer: resolve }))
  }

  function finish(yes: boolean) {
    asked?.answer(yes)
    setAsked(null)
  }

  const dialog = asked && (
    <Modal title={asked.title} onClose={() => finish(false)}>
      <p>{asked.body}</p>
      <div className="modal-actions">
        <button type="button" className="secondary" autoFocus onClick={() => finish(false)}>{t('Cancel')}</button>
        <button type="button" className={asked.danger ? 'primary primary-danger' : 'primary'} onClick={() => finish(true)}>{asked.action}</button>
      </div>
    </Modal>
  )

  return { confirm, dialog }
}
