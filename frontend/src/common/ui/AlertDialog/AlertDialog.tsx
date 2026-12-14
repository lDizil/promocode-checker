import {
  AlertDialog as Primitive,
  AlertDialogBackdrop,
  AlertDialogClose,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from '@ui-sdk/react/alert-dialog'
import type { ReactNode } from 'react'

import { Button } from '../Button/Button.tsx'
import styles from './AlertDialog.module.css'

export interface AlertDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description?: string
  children?: ReactNode
  confirmLabel: string
  cancelLabel?: string
  confirmVariant?: 'primary' | 'danger'
  confirmDisabled?: boolean
  pending?: boolean
  error?: string | null
  onConfirm: () => void
}

export function AlertDialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  confirmLabel,
  cancelLabel = 'Отмена',
  confirmVariant = 'danger',
  confirmDisabled = false,
  pending = false,
  error,
  onConfirm,
}: AlertDialogProps) {
  return (
    <Primitive open={open} onOpenChange={onOpenChange} dismissible={!pending}>
      <AlertDialogBackdrop className={styles.backdrop} />
      <AlertDialogContent className={styles.content}>
        <div className={styles.header}>
          <AlertDialogTitle className={`text-h2 ${styles.title}`}>{title}</AlertDialogTitle>
          {description && (
            <AlertDialogDescription className={`text-body-sm ${styles.description}`}>
              {description}
            </AlertDialogDescription>
          )}
        </div>

        {children && <div className={styles.body}>{children}</div>}

        {error && (
          <p className={`text-body-sm ${styles.error}`} role="alert">
            {error}
          </p>
        )}

        <div className={styles.actions}>
          <AlertDialogClose className={`text-button ${styles.cancel}`} disabled={pending}>
            {cancelLabel}
          </AlertDialogClose>
          <Button variant={confirmVariant} disabled={confirmDisabled} loading={pending} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </div>
      </AlertDialogContent>
    </Primitive>
  )
}
