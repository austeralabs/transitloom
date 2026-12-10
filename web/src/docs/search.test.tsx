import { describe, expect, it } from 'vitest'
import { searchDocs } from './search'

const sections = [
  { id: 'install', title: 'Kurulum', body: <p>Önce <code>docker compose</code> çalıştırın.</p> },
  { id: 'monitoring', title: 'İzleme ve uyarılar', body: <p>Kurulum sırasında <strong>sağlık kontrolü</strong> açılır.</p> },
]

describe('documentation search', () => {
  it('finds Turkish titles without accents and ranks them above body matches', () => {
    expect(searchDocs(sections, 'KURULUM').map(({ section }) => section.id)).toEqual(['install', 'monitoring'])
    expect(searchDocs(sections, 'izleme')[0]?.section.id).toBe('monitoring')
  })

  it('requires all terms and returns a body preview for matches inside markup', () => {
    expect(searchDocs(sections, 'saglik izleme')[0]?.preview).toContain('sağlık kontrolü')
    expect(searchDocs(sections, 'docker izleme')).toEqual([])
  })
})
