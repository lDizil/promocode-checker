import { useState, type FormEvent } from 'react'

import { isMockApi } from '@/common/api-mode.ts'
import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import styles from './AdminLoginCard.module.css'

export interface AdminLoginCardProps {
  onSubmit: (token: string) => void
  pending?: boolean
  error?: string | null
  sessionReason?: 'missing' | 'expired' | 'forbidden' | 'unavailable'
  showDemoHint?: boolean
}

const SESSION_NOTICE: Record<'expired' | 'forbidden' | 'unavailable', string> = {
  expired: 'Предыдущая сессия истекла или была сброшена. Введите актуальный токен.',
  forbidden: 'У прежнего токена больше нет прав доступа к панели каталога.',
  unavailable: 'Не удалось связаться с бэкендом при проверке сессии. Повторите вход позже.',
}

export function AdminLoginCard({
  onSubmit,
  pending = false,
  error,
  sessionReason,
  showDemoHint = isMockApi,
}: AdminLoginCardProps) {
  const [token, setToken] = useState('')
  const [reveal, setReveal] = useState(false)
  const [clientError, setClientError] = useState<string | null>(null)

  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (token.trim() === '') {
      setClientError('Введите Bearer-токен редактора или администратора')
      return
    }
    setClientError(null)
    onSubmit(token)
  }

  const notice = sessionReason && sessionReason !== 'missing' ? SESSION_NOTICE[sessionReason] : null
  const displayError = clientError ?? error ?? null

  return (
    <section className={styles.wrap} aria-labelledby="admin-login-title">
      <div className={styles.card}>
        <div className={styles.head}>
          <span className={styles.iconBadge} aria-hidden="true">
            <Icon icon={icons.KeyRound} size={20} />
          </span>
          <h1 id="admin-login-title" className="text-h1">
            Вход в админку
          </h1>
          <p className={`text-body-sm ${styles.subtitle}`}>
            Введите подписанный JWT с ролью <code>editor</code> или <code>admin</code> либо серверный токен каталога.
            Токен хранится в <code>HttpOnly</code> cookie и не доступен клиентским скриптам.
          </p>
        </div>

        {notice && !displayError && (
          <GotchaNote tone="neutral" icon={icons.Info} showTitle={false}>
            {notice}
          </GotchaNote>
        )}

        <form className={styles.form} onSubmit={submit} noValidate>
          <TextField
            label="Bearer-токен"
            name="token"
            type={reveal ? 'text' : 'password'}
            value={token}
            onValueChange={(value) => {
              setToken(value)
              if (clientError) setClientError(null)
            }}
            placeholder="eyJhbGciOiJIUzI1NiIs..."
            helper="Можно вставить как сам токен, так и строку с префиксом Bearer."
            autoComplete="off"
            disabled={pending}
            required
            trailing={
              <IconButton
                type="button"
                variant="ghost"
                size="sm"
                icon={reveal ? icons.EyeOff : icons.Eye}
                label={reveal ? 'Скрыть токен' : 'Показать токен'}
                onClick={() => setReveal((prev) => !prev)}
              />
            }
          />

          {displayError && (
            <p className={`text-body-sm ${styles.error}`} role="alert">
              <Icon icon={icons.ShieldAlert} size={16} />
              <span>{displayError}</span>
            </p>
          )}

          <Button type="submit" variant="primary" size="lg" block loading={pending}>
            Войти в панель
          </Button>
        </form>

        {showDemoHint && (
          <div className={styles.demoBox}>
            <span className={`text-caption ${styles.demoTitle}`}>Локальный mock-режим</span>
            <p className={`text-body-sm ${styles.demoText}`}>
              Для проверки доступны токены <code>demo-admin-token</code> (администратор) и{' '}
              <code>demo-editor-token</code> (редактор каталога).
            </p>
            <div className={styles.demoActions}>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                disabled={pending}
                onClick={() => {
                  setToken('demo-admin-token')
                  setClientError(null)
                }}
              >
                Подставить admin
              </Button>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                disabled={pending}
                onClick={() => {
                  setToken('demo-editor-token')
                  setClientError(null)
                }}
              >
                Подставить editor
              </Button>
            </div>
          </div>
        )}
      </div>
    </section>
  )
}
