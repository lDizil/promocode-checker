import { useState, type FormEvent } from 'react'

import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Checkbox } from '@/common/ui/Checkbox/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { Switch } from '@/common/ui/Switch/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { CreateMerchantRequestDto } from '../api/admin.dto.ts'
import { ADMIN_KNOWN_CATEGORIES } from '../model/admin.ts'
import {
  buildCreateMerchantRequest,
  createEmptyMerchantDraft,
  hasCreateMerchantErrors,
  validateCreateMerchantDraft,
  type CreateMerchantDraft,
  type CreateMerchantErrors,
} from '../model/merchant-create.ts'
import styles from './CreateMerchantDrawer.module.css'

export interface CreateMerchantDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onSubmit: (payload: CreateMerchantRequestDto) => void
  prefillName?: string
  pending?: boolean
  serverError?: string | null
}

function CreateMerchantFormBody({
  prefillName,
  onClose,
  onSubmit,
  pending,
  serverError,
}: {
  prefillName: string
  onClose: () => void
  onSubmit: (payload: CreateMerchantRequestDto) => void
  pending: boolean
  serverError?: string | null
}) {
  const [draft, setDraft] = useState<CreateMerchantDraft>(() => createEmptyMerchantDraft(prefillName))
  const [errors, setErrors] = useState<CreateMerchantErrors>({})
  const [nextFaqId, setNextFaqId] = useState(1)

  const update = <Key extends keyof CreateMerchantDraft>(key: Key, value: CreateMerchantDraft[Key]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    if (key in errors) {
      setErrors((prev) => ({ ...prev, [key]: undefined }))
    }
  }

  const addFaqItem = () => {
    const id = `faq-${nextFaqId}`
    setNextFaqId((n) => n + 1)
    setDraft((prev) => ({
      ...prev,
      faq: [...prev.faq, { id, question: '', answer: '' }],
    }))
    if (errors.faq) setErrors((prev) => ({ ...prev, faq: undefined }))
  }

  const updateFaqItem = (id: string, field: 'question' | 'answer', value: string) => {
    setDraft((prev) => ({
      ...prev,
      faq: prev.faq.map((item) => (item.id === id ? { ...item, [field]: value } : item)),
    }))
    if (errors.faq) setErrors((prev) => ({ ...prev, faq: undefined }))
  }

  const removeFaqItem = (id: string) => {
    setDraft((prev) => ({
      ...prev,
      faq: prev.faq.filter((item) => item.id !== id),
    }))
    if (errors.faq) setErrors((prev) => ({ ...prev, faq: undefined }))
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    const validation = validateCreateMerchantDraft(draft)
    setErrors(validation)
    if (hasCreateMerchantErrors(validation)) return
    onSubmit(buildCreateMerchantRequest(draft))
  }

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <div className={styles.header}>
        <div className={styles.headerTitle}>
          <span className={`text-caption ${styles.overline}`}>Каталог магазинов</span>
          <h2 className="text-h2">Новый магазин</h2>
        </div>
        <IconButton
          type="button"
          icon={icons.X}
          label="Закрыть панель создания магазина"
          variant="secondary"
          size="sm"
          onClick={onClose}
        />
      </div>

      <div className={styles.scrollBody}>
        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Основные данные</legend>

          <TextField
            label="Название магазина"
            name="merchant-name"
            value={draft.name}
            onValueChange={(value) => update('name', value)}
            placeholder="Например, Selectel"
            maxLength={200}
            error={errors.name}
            required
          />

          <TextField
            label="Сайт магазина (HTTP/HTTPS)"
            name="merchant-site-url"
            type="url"
            value={draft.siteUrl}
            onValueChange={(value) => update('siteUrl', value)}
            placeholder="https://selectel.ru"
            maxLength={2048}
            error={errors.siteUrl}
            required
          />

          <TextField
            label="Slug для фермы проверок (необязательно)"
            name="merchant-slug"
            value={draft.slug}
            onValueChange={(value) => update('slug', value)}
            placeholder="yandex-lavka"
            helper="Канонический код магазина в нижнем регистре и с дефисами (нужен для автопроверки на ферме)."
            maxLength={100}
            error={errors.slug}
          />

          <div className={styles.twoCol}>
            <TextField
              label="Категория (slug)"
              name="merchant-category"
              value={draft.category}
              onValueChange={(value) => update('category', value)}
              placeholder="food"
              maxLength={64}
              error={errors.category}
            />
            <TextField
              label="URL логотипа (необязательно)"
              name="merchant-logo-url"
              value={draft.logoUrl}
              onValueChange={(value) => update('logoUrl', value)}
              placeholder="/brands/logo.svg или https://..."
              maxLength={2048}
              error={errors.logoUrl}
            />
          </div>

          <div className={styles.chipRow} role="group" aria-label="Быстрый выбор категории">
            {ADMIN_KNOWN_CATEGORIES.slice(0, 7).map((cat) => (
              <FilterChip
                key={cat.slug}
                selected={draft.category.trim() === cat.slug}
                disabled={pending}
                onClick={() => update('category', cat.slug)}
              >
                {cat.title}
              </FilterChip>
            ))}
          </div>

          <TextField
            label="Описание магазина"
            name="merchant-description"
            value={draft.description}
            onValueChange={(value) => update('description', value)}
            placeholder="Краткая справка для карточки магазина на витрине"
            multiline
            rows={3}
            maxLength={4000}
            error={errors.description}
          />
        </fieldset>

        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Статусы публикации и проверки</legend>

          <Checkbox
            label="Продвигаемый магазин (featured на главной)"
            name="merchant-featured"
            checked={draft.featured}
            onCheckedChange={(checked) => update('featured', checked === true)}
          />

          <div className={styles.switchList}>
            <Switch
              label="Сразу показывать в публичном каталоге"
              checked={draft.visible}
              onCheckedChange={(next) => update('visible', next)}
            />
            <Switch
              label="Включить проверку промокодов (auto_check)"
              checked={draft.verificationEnabled}
              onCheckedChange={(next) => update('verificationEnabled', next)}
            />
          </div>
        </fieldset>

        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Инструкция и FAQ</legend>

          <TextField
            label="Как применить промокод (по шагу в строке)"
            name="merchant-how-to-apply"
            value={draft.howToApplyText}
            onValueChange={(value) => update('howToApplyText', value)}
            placeholder={'Соберите корзину\nВведите код на этапе оформления заказа'}
            multiline
            rows={3}
            error={errors.howToApplyText}
          />

          <div className={styles.faqList}>
            {draft.faq.map((item, index) => (
              <div key={item.id} className={styles.faqCard}>
                <div className={styles.faqCardHeader}>
                  <span className="text-body-sm-strong">Вопрос #{index + 1}</span>
                  <Button type="button" variant="danger-ghost" size="sm" onClick={() => removeFaqItem(item.id)}>
                    Удалить
                  </Button>
                </div>
                <TextField
                  label="Вопрос"
                  name={`faq-question-${item.id}`}
                  value={item.question}
                  onValueChange={(value) => updateFaqItem(item.id, 'question', value)}
                  maxLength={300}
                />
                <TextField
                  label="Ответ"
                  name={`faq-answer-${item.id}`}
                  value={item.answer}
                  onValueChange={(value) => updateFaqItem(item.id, 'answer', value)}
                  multiline
                  rows={2}
                  maxLength={2000}
                />
              </div>
            ))}

            {draft.faq.length < 20 && (
              <div>
                <Button type="button" variant="secondary" size="sm" icon={icons.Plus} onClick={addFaqItem}>
                  Добавить вопрос FAQ
                </Button>
              </div>
            )}

            {errors.faq && (
              <p className={`text-body-sm ${styles.fieldError}`} role="alert">
                {errors.faq}
              </p>
            )}
          </div>
        </fieldset>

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
          Создать магазин
        </Button>
      </div>
    </form>
  )
}

export function CreateMerchantDrawer({
  open,
  onOpenChange,
  onSubmit,
  prefillName = '',
  pending = false,
  serverError,
}: CreateMerchantDrawerProps) {
  return (
    <Drawer
      open={open}
      onOpenChange={(next) => {
        if (!pending) onOpenChange(next)
      }}
      side="end"
      size="md"
      label="Создание магазина"
    >
      {open && (
        <CreateMerchantFormBody
          key={prefillName}
          prefillName={prefillName}
          onClose={() => onOpenChange(false)}
          onSubmit={onSubmit}
          pending={pending}
          serverError={serverError}
        />
      )}
    </Drawer>
  )
}
