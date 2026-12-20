import { useState, type FormEvent } from 'react'

import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'

import {
  isAdminApiError,
  type AdminMerchantDto,
  type CreateMerchantRequestDto,
  type CreateOfferRequestDto,
} from '../api/admin.dto.ts'
import type { StaffMerchant } from '../model/admin.ts'
import {
  buildCreateOfferRequest,
  createEmptyOfferDraft,
  hasOfferWriteErrors,
  validateCreateOfferDraft,
  type OfferWriteDraft,
  type OfferWriteErrors,
} from '../model/offer-write.ts'
import { CreateMerchantDrawer } from './CreateMerchantDrawer.tsx'
import styles from './CreateOfferDrawer.module.css'
import { OfferWriteFields } from './OfferWriteFields.tsx'

export interface CreateOfferDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  merchants: readonly StaffMerchant[]
  defaultMerchantId?: string
  onSubmit: (payload: CreateOfferRequestDto) => void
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

function CreateOfferFormBody({
  merchants,
  defaultMerchantId,
  onClose,
  onSubmit,
  onCreateMerchant,
  creatingMerchant = false,
  pending,
  serverError,
}: {
  merchants: readonly StaffMerchant[]
  defaultMerchantId: string
  onClose: () => void
  onSubmit: (payload: CreateOfferRequestDto) => void
  onCreateMerchant?: (payload: CreateMerchantRequestDto) => Promise<AdminMerchantDto | StaffMerchant>
  creatingMerchant?: boolean
  pending: boolean
  serverError?: string | null
}) {
  const [draft, setDraft] = useState<OfferWriteDraft>(() => createEmptyOfferDraft(defaultMerchantId))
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
    const validation = validateCreateOfferDraft(draft)
    setErrors(validation)
    if (hasOfferWriteErrors(validation)) return
    onSubmit(buildCreateOfferRequest(draft))
  }

  return (
    <>
      <form className={styles.form} onSubmit={handleSubmit} noValidate>
        <div className={styles.header}>
          <div className={styles.headerTitle}>
            <span className={`text-caption ${styles.overline}`}>Каталог офферов</span>
            <h2 className="text-h2">Новый оффер</h2>
          </div>
          <IconButton
            type="button"
            icon={icons.X}
            label="Закрыть панель создания оффера"
            variant="secondary"
            size="sm"
            onClick={onClose}
          />
        </div>

        <div className={styles.scrollBody}>
          <OfferWriteFields
            mode="create-offer"
            draft={draft}
            errors={errors}
            merchants={mergedMerchants}
            pending={pending}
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
            Создать оффер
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

export function CreateOfferDrawer({
  open,
  onOpenChange,
  merchants,
  defaultMerchantId = '',
  onSubmit,
  onCreateMerchant,
  creatingMerchant = false,
  pending = false,
  serverError,
}: CreateOfferDrawerProps) {
  return (
    <Drawer
      open={open}
      onOpenChange={(next) => {
        if (!pending) onOpenChange(next)
      }}
      side="end"
      size="md"
      scroll="inner"
      label="Создание оффера"
    >
      {open && (
        <CreateOfferFormBody
          key={defaultMerchantId}
          merchants={merchants}
          defaultMerchantId={defaultMerchantId}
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
