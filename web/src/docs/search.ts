import { isValidElement, type ReactNode } from 'react'
import type { DocSection } from './content'

function readText(node: ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(readText).join(' ')
  if (isValidElement<{ children?: ReactNode }>(node)) return readText(node.props.children)
  return ''
}

function normalize(text: string) {
  return text.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').replaceAll('ı', 'i')
}

export function searchDocs(sections: DocSection[], query: string) {
  const terms = normalize(query.trim()).split(/\s+/).filter(Boolean)
  return sections.flatMap((section) => {
    const title = normalize(section.title)
    const body = readText(section.body).replace(/\s+/g, ' ').trim()
    const normalizedBody = normalize(body)
    if (!terms.every((term) => title.includes(term) || normalizedBody.includes(term))) return []
    const titleMatches = terms.filter((term) => title.includes(term)).length
    const matchingTerm = terms.find((term) => !title.includes(term))
    const match = matchingTerm ? normalizedBody.indexOf(matchingTerm) : 0
    const start = match > 35 ? body.lastIndexOf(' ', match - 35) + 1 : 0
    const end = body.indexOf(' ', start + 135)
    const preview = (start > 0 ? '…' : '') + body.slice(start, end < 0 ? undefined : end) + (end < 0 ? '' : '…')
    return [{ section, titleMatches, preview }]
  }).sort((a, b) => b.titleMatches - a.titleMatches)
}
