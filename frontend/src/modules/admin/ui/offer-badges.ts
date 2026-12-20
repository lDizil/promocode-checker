import type { TagTone } from '@/common/ui/Tag/index.ts'

import type { AdminCheckStatus } from '../api/admin.dto.ts'

export function scoreTone(score: number | null): TagTone {
  if (score === null) return 'neutral'
  if (score >= 75) return 'success'
  if (score >= 40) return 'warning'
  return 'danger'
}

export function checkStatusTone(status: AdminCheckStatus): TagTone {
  if (status === 'applied') return 'success'
  if (status === 'rejected') return 'danger'
  return 'warning'
}
