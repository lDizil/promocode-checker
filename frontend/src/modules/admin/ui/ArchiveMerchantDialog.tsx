import { useState } from 'react'

import { AlertDialog } from '@/common/ui/AlertDialog/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { AdminMerchant } from '../model/admin.ts'
import styles from './ArchiveMerchantDialog.module.css'

export interface ArchiveMerchantDialogProps {
  merchant: AdminMerchant | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: (merchantId: string) => void
  pending?: boolean
  error?: string | null
}

export function ArchiveMerchantDialog({
  merchant,
  open,
  onOpenChange,
  onConfirm,
  pending = false,
  error,
}: ArchiveMerchantDialogProps) {
  const [typedName, setTypedName] = useState('')

  const handleOpenChange = (next: boolean) => {
    if (!next) setTypedName('')
    onOpenChange(next)
  }

  const matchesName = merchant !== null && typedName.trim() === merchant.name.trim()

  return (
    <AlertDialog
      open={open && merchant !== null}
      onOpenChange={handleOpenChange}
      title={merchant ? `Архивировать «${merchant.name}»?` : 'Архивировать магазин?'}
      description="Это действие нельзя отменить через интерфейс админки. После архивации любые правки и переключения флагов будут заблокированы."
      confirmLabel="Архивировать навсегда"
      confirmVariant="danger"
      confirmDisabled={!matchesName}
      pending={pending}
      error={error}
      onConfirm={() => {
        if (merchant) onConfirm(merchant.id)
      }}
    >
      {merchant && (
        <div className={styles.impact}>
          <GotchaNote tone="warning" title="Что произойдёт" icon={icons.TriangleAlert}>
            Магазин и его промокоды ({merchant.promoCodeCount} шт.) исчезнут из публичного каталога и поиска. История
            проверок ({merchant.promoCheckCount} записей) останется в базе данных.
          </GotchaNote>

          <TextField
            label={`Введите название магазина «${merchant.name}» для подтверждения`}
            name="confirm-archive-name"
            value={typedName}
            onValueChange={setTypedName}
            placeholder={merchant.name}
            autoComplete="off"
            disabled={pending}
          />
        </div>
      )}
    </AlertDialog>
  )
}
