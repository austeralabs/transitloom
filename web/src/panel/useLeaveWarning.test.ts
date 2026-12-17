import { expect, it, vi } from 'vitest'
import { leaveUnsaved } from './useLeaveWarning'

it('keeps the form open if discarding a local edit is cancelled', async () => {
  const leave = vi.fn()
  const ask = vi.fn(async () => false)
  await leaveUnsaved(ask, leave, true)
  expect(ask).toHaveBeenCalledOnce()
  expect(leave).not.toHaveBeenCalled()
})

it('discards once on confirmation and skips the question for an unchanged form', async () => {
  const leave = vi.fn()
  const ask = vi.fn(async () => true)
  await leaveUnsaved(ask, leave, true)
  expect(ask).toHaveBeenCalledOnce()
  expect(leave).toHaveBeenCalledOnce()
  await leaveUnsaved(ask, leave, false)
  expect(ask).toHaveBeenCalledOnce()
  expect(leave).toHaveBeenCalledTimes(2)
})
