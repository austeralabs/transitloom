import { t } from './i18n'
import { useEffect, useId, useRef, useState, type KeyboardEvent, type Ref } from 'react'
import { ApiError, fetchPlaces, type Coordinate, type PlaceMatch } from './api'
import { describePlace } from './format'

const DEBOUNCE_MS = 250
const MIN_LENGTH = 2

export type PickedPoint = Coordinate & { label: string }

type Search =
  | { status: 'idle' }
  | { status: 'loading' }
  | { status: 'ready'; places: PlaceMatch[] }
  | { status: 'error'; message: string }

type Props = {
  kind: 'from' | 'to'
  label: string
  point: PickedPoint | null
  active: boolean
  inputRef?: Ref<HTMLInputElement>
  onFocus: () => void
  onPick: (point: PickedPoint) => void
  onClear: () => void
}

/** A text box that searches places, following the ARIA combobox pattern so it works from the keyboard. */
export function PlaceField({ kind, label, point, active, inputRef, onFocus, onPick, onClear }: Props) {
  const id = useId()
  // Null while the box simply shows the chosen point, so picking on the map updates it too.
  const [typed, setTyped] = useState<string | null>(null)
  const [search, setSearch] = useState<Search>({ status: 'idle' })
  const [open, setOpen] = useState(false)
  const [highlighted, setHighlighted] = useState(0)
  const generation = useRef(0)

  useEffect(() => {
    const text = typed?.trim() ?? ''
    if (text.length < MIN_LENGTH) return

    const controller = new AbortController()
    const current = ++generation.current
    const timer = window.setTimeout(() => {
      setSearch({ status: 'loading' })
      fetchPlaces(text, controller.signal).then(
        ({ places }) => {
          if (current !== generation.current) return
          setSearch({ status: 'ready', places })
          setHighlighted(0)
        },
        (error) => {
          if (current !== generation.current || controller.signal.aborted) return
          setSearch({ status: 'error', message: error instanceof ApiError ? error.message : t('The search failed. Try again.') })
        },
      )
    }, DEBOUNCE_MS)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [typed])

  const places = search.status === 'ready' ? search.places : []
  const searchable = (typed?.trim().length ?? 0) >= MIN_LENGTH
  const showList = open && searchable && search.status !== 'idle'
  const listId = `${id}-list`
  const optionId = (index: number) => `${id}-option-${index}`

  function choose(place: PlaceMatch) {
    setTyped(null)
    setOpen(false)
    setSearch({ status: 'idle' })
    onPick({ latitude: place.latitude, longitude: place.longitude, label: place.area ? `${place.name}, ${place.area}` : place.name })
  }

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'Escape' && showList) {
      event.preventDefault()
      setOpen(false)
    } else if (event.key === 'ArrowDown' && places.length > 0) {
      event.preventDefault()
      setOpen(true)
      setHighlighted((index) => (index + 1) % places.length)
    } else if (event.key === 'ArrowUp' && places.length > 0) {
      event.preventDefault()
      setOpen(true)
      setHighlighted((index) => (index - 1 + places.length) % places.length)
    } else if (event.key === 'Enter' && showList && places[highlighted]) {
      event.preventDefault()
      choose(places[highlighted])
    }
  }

  return (
    <div className={`place-field ${active ? 'active' : ''}`}>
      <span className={`point-mark point-${kind}`} aria-hidden="true">{kind === 'from' ? 'A' : 'B'}</span>
      <label className="place-input">
        <span className="point-label">{label}</span>
        <input
          ref={inputRef}
          type="text"
          role="combobox"
          aria-label={label}
          aria-expanded={showList}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={showList && places.length > 0 ? optionId(highlighted) : undefined}
          autoComplete="off"
          placeholder={t('Address, stop or stop code')}
          value={typed ?? point?.label ?? ''}
          onFocus={(event) => {
            onFocus()
            event.target.select()
          }}
          // A box can keep focus after a pick moved on to the other point, so no focus event would fire.
          onClick={onFocus}
          onBlur={() => setOpen(false)}
          onChange={(event) => {
            setTyped(event.target.value)
            setOpen(true)
            // The text no longer describes the chosen point, so neither should the route.
            if (point) onClear()
          }}
          onKeyDown={onKeyDown}
        />
      </label>

      <ul id={listId} role="listbox" aria-label={t('{label} results', { label })} className="place-list" hidden={!showList}>
        {search.status === 'loading' && <li role="option" aria-selected="false" aria-disabled="true" className="place-note">{t('Searching…')}</li>}
        {search.status === 'error' && <li role="option" aria-selected="false" aria-disabled="true" className="place-note place-error">{search.message}</li>}
        {search.status === 'ready' && places.length === 0 && <li role="option" aria-selected="false" aria-disabled="true" className="place-note">{t('No results.')}</li>}
        {places.map((place, index) => (
          <li
            key={`${place.type}-${place.name}-${place.area}`}
            id={optionId(index)}
            role="option"
            aria-selected={index === highlighted}
            className={`place-option ${index === highlighted ? 'highlighted' : ''}`}
            // Mouse down, not click: a click would come after the box loses focus and closes the list.
            onMouseDown={(event) => {
              event.preventDefault()
              choose(place)
            }}
            onMouseEnter={() => setHighlighted(index)}
          >
            <span className="place-name">{place.name}</span>
            {describePlace(place) && <span className="muted">{describePlace(place)}</span>}
          </li>
        ))}
      </ul>
    </div>
  )
}
