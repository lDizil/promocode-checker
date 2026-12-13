import { Switch as Primitive, SwitchThumb } from '@ui-sdk/react/switch'

import styles from './Switch.module.css'

export interface SwitchProps {
  label: string
  /** Hide visible text while keeping an accessible name (e.g. inside dense table cells). */
  hideLabel?: boolean
  checked?: boolean
  defaultChecked?: boolean
  onCheckedChange?: (checked: boolean) => void
  disabled?: boolean
  /** Blocks further toggles and shows an inline spinner while a mutation runs. */
  pending?: boolean
  name?: string
  className?: string
}

export function Switch({
  label,
  hideLabel = false,
  checked,
  defaultChecked,
  onCheckedChange,
  disabled = false,
  pending = false,
  name,
  className,
}: SwitchProps) {
  const control = (
    <Primitive
      checked={checked}
      defaultChecked={defaultChecked}
      onCheckedChange={(next, details) => {
        if (pending) {
          details.cancel()
          return
        }
        onCheckedChange?.(next)
      }}
      disabled={disabled}
      name={name}
      aria-label={hideLabel ? label : undefined}
      aria-busy={pending || undefined}
      data-pending={pending ? '' : undefined}
      className={[styles.track, hideLabel && className].filter(Boolean).join(' ')}
    >
      <SwitchThumb className={styles.thumb}>
        {pending && <span className={styles.spinner} aria-hidden="true" />}
      </SwitchThumb>
    </Primitive>
  )

  if (hideLabel) return control

  return (
    <label className={[styles.root, className].filter(Boolean).join(' ')} data-disabled={disabled ? '' : undefined}>
      {control}
      <span className={styles.label}>{label}</span>
    </label>
  )
}
