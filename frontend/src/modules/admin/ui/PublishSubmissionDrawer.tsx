import { useState, type FormEvent } from 'react'

import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'

import {
  isAdminApiError,
  type AdminMerchantDto,
  type CreateMerchantRequestDto,
  type PublishSubmissionRequestDto,
} from '../api/admin.dto.ts'
import { SUBMISSION_SOURCE_KIND_LABELS, type AdminSubmission, type StaffMerchant } from '../model/admin.ts'
import {
  buildPublishSubmissionRequest,
  hasOfferWriteErrors,
  submissionToPublishDraft,
  validatePublishSubmissionDraft,
  type OfferWriteDraft,
  type OfferWriteErrors,
} from '../model/offer-write.ts'
import { CreateMerchantDrawer } from './CreateMerchantDrawer.tsx'
import { OfferWriteFields } from './OfferWriteFields.tsx'
import styles from './PublishSubmissionDrawer.module.css'

export interface PublishSubmissionDrawerProps {
  submission: AdminSubmission | null
  merchants: readonly StaffMerchant[]
  open: boolean
  onOpenChange: (open: boolean) => void
  onSubmit: (submissionId: string, payload: PublishSubmissionRequestDto) => void
  onCreateMerchant?: (payload: CreateMerchantRequestDto) => Promise<AdminMerchantDto | StaffMerchant>
  creatingMerchant?: boolean
  pending?: boolean
  serverError?: string | null
}

function toStaffMerchantOption(created: AdminMerchantDto | StaffMerchant): StaffMerchant {
  if ('siteUrl' in created) return created
  return {
    id: created.id,
    name: created.name,
    siteUrl: created.site_url,
    category: null,
    categorySlug: null,
    verificationEnabled: created.effective_verification_enabled,
  }
}

function PublishSubmissionFormBody({
  submission,
  merchants,
  onClose,
  onSubmit,
  onCreateMerchant,
  creatingMerchant = false,
  pending,
  serverError,
}: {
  submission: AdminSubmission
  merchants: readonly StaffMerchant[]
  onClose: () => void
  onSubmit: (submissionId: string, payload: PublishSubmissionRequestDto) => void
  onCreateMerchant?: (payload: CreateMerchantRequestDto) => Promise<AdminMerchantDto | StaffMerchant>
  creatingMerchant?: boolean
  pending: boolean
  serverError?: string | null
}) {
  const [draft, setDraft] = useState<OfferWriteDraft>(() => submissionToPublishDraft(submission))
  const [errors, setErrors] = useState<OfferWriteErrors>({})
  const [createdMerchants, setCreatedMerchants] = useState<StaffMerchant[]>([])
  const [createMerchantOpen, setCreateMerchantOpen] = useState(false)
  const [createMerchantError, setCreateMerchantError] = useState<string | null>(null)

  const mergedMerchants: StaffMerchant[] = [
    ...createdMerchants.filter((extra) => !merchants.some((m) => m.id === extra.id)),
    ...merchants,
  ]

  const update = <Key extends keyof OfferWriteDraft>(key: Key, value: OfferWriteDraft[Key]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    if (key in errors) {
      setErrors((prev) => ({ ...prev, [key]: undefined }))
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    const validation = validatePublishSubmissionDraft(draft)
    setErrors(validation)
    if (hasOfferWriteErrors(validation)) return
    onSubmit(submission.id, buildPublishSubmissionRequest(draft))
  }

  const createMerchantLabel =
    submission.merchantId === null ? `Создать «${submission.submittedMerchantName}»` : 'Создать магазин'

  return (
    <>
      <form className={styles.form} onSubmit={handleSubmit} noValidate>
        <div className={styles.header}>
          <div className={styles.headerTitle}>
            <span className={`text-caption ${styles.overline}`}>Публикация заявки в каталог</span>
            <h2 className="text-h2">{submission.code}</h2>
          </div>
          <IconButton
            type="button"
            icon={icons.X}
            label="Закрыть панель публикации заявки"
            variant="secondary"
            size="sm"
            onClick={onClose}
          />
        </div>

        <div className={styles.scrollBody}>
          <div className={styles.summaryBox}>
            <span className="text-body-sm-strong">
              Данные от пользователя: «{submission.submittedMerchantName}» — {submission.value}
            </span>
            <p className={`text-caption ${styles.summaryMeta}`}>
              Источник: {SUBMISSION_SOURCE_KIND_LABELS[submission.sourceKind]}
              {submission.sourceUrl ? ` (${submission.sourceUrl})` : ''} · Самопроверка:{' '}
              {submission.selfChecked ? 'да' : 'нет'}
            </p>
          </div>

          {submission.isPersonalSuspected && (
            <GotchaNote tone="warning" title="Проверьте, не персональный ли это код" icon={icons.TriangleAlert}>
              Эвристика пометила заявку ({submission.personalFlagReason ?? 'обнаружен маркер персонального кода'}).
              Персональные и одноразовые промокоды запрещено публиковать в каталог — при подтверждении отклоните заявку.
            </GotchaNote>
          )}

          {submission.merchantId === null && draft.merchantId === '' && (
            <GotchaNote tone="neutral" icon={icons.Info} showTitle={false}>
              Магазин «{submission.submittedMerchantName}» ещё не привязан к каталогу. Выберите существующий магазин из
              списка или создайте новый прямо отсюда — он выберется автоматически.
            </GotchaNote>
          )}

          <OfferWriteFields
            mode="publish-submission"
            draft={draft}
            errors={errors}
            merchants={mergedMerchants}
            pending={pending}
            createMerchantLabel={createMerchantLabel}
            onOpenCreateMerchant={
              onCreateMerchant
                ? () => {
                    setCreateMerchantError(null)
                    setCreateMerchantOpen(true)
                  }
                : undefined
            }
            onUpdate={update}
          />

          {serverError && (
            <p className={`text-body-sm ${styles.serverError}`} role="alert">
              {serverError}
            </p>
          )}
        </div>

        <div className={styles.footer}>
          <Button type="button" variant="secondary" disabled={pending} onClick={onClose}>
            Отмена
          </Button>
          <Button type="submit" variant="primary" loading={pending}>
            Опубликовать в каталог
          </Button>
        </div>
      </form>

      {onCreateMerchant && (
        <CreateMerchantDrawer
          open={createMerchantOpen}
          onOpenChange={(next) => {
            setCreateMerchantOpen(next)
            if (!next) setCreateMerchantError(null)
          }}
          prefillName={submission.submittedMerchantName}
          pending={creatingMerchant}
          serverError={createMerchantError}
          onSubmit={(payload) => {
            setCreateMerchantError(null)
            void onCreateMerchant(payload)
              .then((created) => {
                const option = toStaffMerchantOption(created)
                setCreatedMerchants((prev) => [option, ...prev])
                update('merchantId', option.id)
                setCreateMerchantOpen(false)
              })
              .catch((err: unknown) => {
                setCreateMerchantError(isAdminApiError(err) ? err.serverMessage : 'Не удалось создать магазин')
              })
          }}
        />
      )}
    </>
  )
}

export function PublishSubmissionDrawer({
  submission,
  merchants,
  open,
  onOpenChange,
  onSubmit,
  onCreateMerchant,
  creatingMerchant = false,
  pending = false,
  serverError,
}: PublishSubmissionDrawerProps) {
  return (
    <Drawer
      open={open && submission !== null}
      onOpenChange={(next) => {
        if (!pending) onOpenChange(next)
      }}
      side="end"
      size="md"
      scroll="inner"
      label={submission ? `Публикация заявки ${submission.code}` : 'Публикация заявки'}
    >
      {submission && (
        <PublishSubmissionFormBody
          key={submission.id}
          submission={submission}
          merchants={merchants}
          onClose={() => onOpenChange(false)}
          onSubmit={onSubmit}
          onCreateMerchant={onCreateMerchant}
          creatingMerchant={creatingMerchant}
          pending={pending}
          serverError={serverError}
        />
      )}
    </Drawer>
  )
}
