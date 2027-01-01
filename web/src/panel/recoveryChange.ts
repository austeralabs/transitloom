import { fromDateInput } from '../format'
import type { CalendarChange } from './adminApi'
import type { ScheduleDraft } from './LineForm'

export function recoveryChange(ids: string[], draft: Pick<ScheduleDraft, 'days' | 'start' | 'end'>, reference: string, confirmed: boolean): CalendarChange | null {
  if (!confirmed || !reference.trim() || !ids.length || !draft.days.some(Boolean) || !draft.start || draft.end < draft.start) return null
  return {
    confirmed, reference: reference.trim(),
    periods: ids.map(serviceId => ({ serviceId, days: draft.days, startDate: fromDateInput(draft.start), endDate: fromDateInput(draft.end) })),
  }
}
