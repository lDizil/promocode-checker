import { useState } from 'react'

import { AlertDialog } from '@/common/ui/AlertDialog/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { RejectSubmissionRequestDto } from '../api/admin.dto.ts'
import type { AdminSubmission } from '../model/admin.ts'
import { buildRejectSubmissionRequest, validateRejectReason } from '../model/offer-write.ts'
import styles from './RejectSubmissionDialog.module.css'

export interface RejectSubmissionDialogProps {
  submission: AdminSubmission | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: (submissionId: string, payload: RejectSubmissionRequestDto) => void
  pending?: boolean
  error?: string | null
}

const REASON_PRESETS: readonly string[] = [
  'Персональный или одноразовый промокод',
  'Дубликат существующего активного оффера',
  'Промокод не сработал при проверке',
  'Недостаточно данных об условиях акции',
]

export function RejectSubmissionDialog({
  submission,
  open,
  onOpenChange,
  onConfirm,
  pending = false,
  error,
}: RejectSubmissionDialogProps) {
  const [reason, setReason] = useState('')
  const [clientError, setClientError] = useState<string | null>(null)

  const handleOpenChange = (next: boolean) => {
    if (!next) {
      setReason('')
      setClientError(null)
    }
    onOpenChange(next)
  }

  const handleConfirm = () => {
    if (!submission) return
    const validationError = validateRejectReason(reason)
    if (validationError) {
      setClientError(validationError)
      return
    }
    setClientError(null)
    onConfirm(submission.id, buildRejectSubmissionRequest(reason))
  }

  return (
    <AlertDialog
      open={open && submission !== null}
      onOpenChange={handleOpenChange}
      title={submission ? `Отклонить заявку ${submission.code}?` : 'Отклонить заявку?'}
      description={
        submission
          ? `Заявка для «${submission.merchantName ?? submission.submittedMerchantName}» (${submission.value}) не попадёт в каталог.`
          : undefined
      }
      confirmLabel="Отклонить заявку"
      confirmVariant="danger"
      pending={pending}
      error={error}
      onConfirm={handleConfirm}
    >
      {submission && (
        <div className={styles.body}>
          <div className={styles.presets} role="group" aria-label="Типовые причины отклонения">
            {REASON_PRESETS.map((preset) => (
              <FilterChip
                key={preset}
                selected={reason.trim() === preset}
                disabled={pending}
                onClick={() => {
                  setReason(preset)
                  if (clientError) setClientError(null)
                }}
              >
                {preset}
              </FilterChip>
            ))}
          </div>

          <TextField
            label="Причина отклонения"
            name="reject-submission-reason"
            value={reason}
            onValueChange={(value) => {
              setReason(value)
              if (clientError) setClientError(null)
            }}
            placeholder="Укажите конкретную причину для журнала модерации"
            multiline
            rows={3}
            maxLength={500}
            error={clientError ?? undefined}
            disabled={pending}
            required
          />
        </div>
      )}
    </AlertDialog>
  )
}
