import { useState, type FormEvent } from 'react'

import { Button } from '@/common/ui/Button/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { MerchantPatchDto } from '../api/admin.dto.ts'
import { canMutateMerchant, formatAdminDateTime, type AdminMerchant } from '../model/admin.ts'
import {
  buildMerchantPatch,
  hasMerchantEditErrors,
  merchantToDraft,
  validateMerchantDraft,
  type MerchantEditDraft,
  type MerchantEditErrors,
} from '../model/merchant-patch.ts'
import styles from './MerchantEditForm.module.css'

export interface MerchantEditFormProps {
  merchant: AdminMerchant
  onSubmit: (patch: MerchantPatchDto) => void
  pending?: boolean
  serverError?: string | null
}

export function MerchantEditForm({ merchant, onSubmit, pending = false, serverError }: MerchantEditFormProps) {
  const [draft, setDraft] = useState<MerchantEditDraft>(() => merchantToDraft(merchant))
  const [errors, setErrors] = useState<MerchantEditErrors>({})
  const mutable = canMutateMerchant(merchant)
  const patch = buildMerchantPatch(merchant, draft)
  const dirty = patch !== null

  const updateField = <Key extends keyof MerchantEditDraft>(key: Key, value: MerchantEditDraft[Key]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    if (errors[key]) {
      setErrors((prev) => ({ ...prev, [key]: undefined }))
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (!mutable) return
    const validation = validateMerchantDraft(draft)
    setErrors(validation)
    if (hasMerchantEditErrors(validation)) return
    const nextPatch = buildMerchantPatch(merchant, draft)
    if (nextPatch) onSubmit(nextPatch)
  }

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      {!mutable && (
        <GotchaNote tone="neutral" icon={icons.Archive} showTitle={false}>
          Магазин переведён в архив
          {merchant.archivedAt ? ` ${formatAdminDateTime(merchant.archivedAt)}` : ''}. Редактирование и переключение
          флагов недоступны — данные сохранены в режиме чтения.
        </GotchaNote>
      )}

      <div className={styles.grid}>
        <TextField
          label="Название магазина"
          name="merchant-name"
          value={draft.name}
          onValueChange={(value) => updateField('name', value)}
          error={errors.name}
          maxLength={200}
          disabled={!mutable || pending}
          required
        />

        <TextField
          label="Адрес сайта"
          name="merchant-site-url"
          type="url"
          value={draft.siteUrl}
          onValueChange={(value) => updateField('siteUrl', value)}
          placeholder="https://example.ru"
          helper="Абсолютный HTTP(S)-адрес без логина и пароля"
          error={errors.siteUrl}
          maxLength={2048}
          disabled={!mutable || pending}
          required
        />
      </div>

      <TextField
        label="Описание"
        name="merchant-description"
        value={draft.description}
        onValueChange={(value) => updateField('description', value)}
        placeholder="Короткое описание магазина для публичной страницы"
        helper="Оставьте пустым, чтобы очистить описание (отправится null)."
        error={errors.description}
        multiline
        rows={4}
        maxLength={4000}
        disabled={!mutable || pending}
      />

      {serverError && (
        <p className={`text-body-sm ${styles.serverError}`} role="alert">
          {serverError}
        </p>
      )}

      {mutable && (
        <div className={styles.actions}>
          <Button type="submit" variant="primary" loading={pending} disabled={!dirty}>
            Сохранить изменения
          </Button>
          {dirty && (
            <Button
              type="button"
              variant="secondary"
              disabled={pending}
              onClick={() => {
                setDraft(merchantToDraft(merchant))
                setErrors({})
              }}
            >
              Отменить правки
            </Button>
          )}
        </div>
      )}
    </form>
  )
}
