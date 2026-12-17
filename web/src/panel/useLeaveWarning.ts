import { useEffect } from 'react'
import { t } from '../i18n'
import { useConfirm } from './Dialog'

// How many forms on the page hold changes that are not saved yet.
let unsaved = 0

/** Marks a form as holding unsaved changes: the browser asks before a reload or close, and `leaveUnsaved` before the panel moves on. */
export function useLeaveWarning(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return
    unsaved++
    const ask = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', ask)
    return () => {
      unsaved--
      window.removeEventListener('beforeunload', ask)
    }
  }, [dirty])
}

export const hasUnsaved = () => unsaved > 0

/** Runs `leave` at once, or once the user agrees to drop the changes a form has not saved. */
export async function leaveUnsaved(confirm: ReturnType<typeof useConfirm>['confirm'], leave: () => void, dirty = hasUnsaved()) {
  if (dirty && !(await confirm({ title: t('You have unsaved changes'), body: t('If you leave, the changes you have not saved will be lost.'), action: t('Leave without saving'), danger: true }))) return
  leave()
}

/** Closing a modal discards only its own edits. Navigating away discards the underlying page too. */
export function useFormClose(dirty: boolean, onClose: () => void) {
  useLeaveWarning(dirty)
  const { confirm, dialog } = useConfirm()
  return { close: () => void leaveUnsaved(confirm, onClose, dirty), dialog }
}
