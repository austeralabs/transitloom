import { File as FileIcon, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { fileMatches, formatFileSize } from '../format'
import { t } from '../i18n'

/** A file picker that also takes a dropped file. The real input lies over the whole area, so that clicks, drops, keyboard and `required` all stay the browser's own. */
export function FileField({ label, accept, name, required, onChoose }: { label: string; accept: string; name?: string; required?: boolean; onChoose: (file: File | null) => void }) {
  const [file, setFile] = useState<File | null>(null)
  const [dragging, setDragging] = useState(false)
  const [refused, setRefused] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const kept = useRef<File | null>(null)
  const types = accept.split(',').filter((type) => type.startsWith('.')).join(', ')

  // Emptied on each click, so that a file fixed and chosen again under its old name still counts as a change; this puts it back if the dialog is cancelled.
  useEffect(() => {
    const element = input.current
    const restore = () => {
      if (!element || !kept.current) return
      const files = new DataTransfer()
      files.items.add(kept.current)
      element.files = files.files
    }
    element?.addEventListener('cancel', restore)
    return () => element?.removeEventListener('cancel', restore)
  }, [])

  function choose(element: HTMLInputElement) {
    const chosen = element.files?.[0] ?? null
    // A browser checks `accept` in its own dialog, but not for a dropped file.
    const fits = !chosen || fileMatches(chosen, accept)
    if (!fits) element.value = ''
    kept.current = fits ? chosen : null
    setRefused(!fits)
    setFile(fits ? chosen : null)
    onChoose(fits ? chosen : null)
  }

  return (
    <label className="field">
      <span>{label}</span>
      <span className={`file-field ${dragging ? 'dragging' : ''} ${file ? 'chosen' : ''}`}>
        <input
          ref={input}
          type="file"
          name={name}
          required={required}
          accept={accept}
          onClick={(event) => {
            event.currentTarget.value = ''
          }}
          onChange={(event) => choose(event.target)}
          onDragEnter={() => setDragging(true)}
          onDragLeave={() => setDragging(false)}
          onDrop={() => setDragging(false)}
        />
        {file ? <FileIcon size={20} aria-hidden="true" /> : <Upload size={20} aria-hidden="true" />}
        <span className="file-text">
          <span className="file-title">{file ? file.name : t('Choose a file or drop it here')}</span>
          <span className="muted">{file ? formatFileSize(file.size) : types}</span>
        </span>
        {file && <span className="file-change">{t('Change')}</span>}
      </span>
      {refused && <span role="alert" className="form-error">{t('This kind of file is not accepted. Accepted: {types}', { types })}</span>}
    </label>
  )
}
