import type { CreateMerchantRequestDto, MerchantFaqItemDto } from '../api/admin.dto.ts'
import { validateAdminCategorySlug } from './admin.ts'
import { isValidHttpUrl } from './merchant-patch.ts'

const MAX_NAME_LEN = 200
const MAX_SLUG_LEN = 100
const MAX_URL_LEN = 2048
const MAX_DESCRIPTION_LEN = 4000
const MAX_HOW_TO_APPLY_STEPS = 20
const MAX_HOW_TO_APPLY_STEP_LEN = 500
const MAX_FAQ_ITEMS = 20
const MAX_FAQ_QUESTION_LEN = 300
const MAX_FAQ_ANSWER_LEN = 2000

const RELATIVE_LOGO_RE = /^\/[a-zA-Z0-9/._-]+$/
const MERCHANT_SLUG_RE = /^[a-z0-9]+(?:-[a-z0-9]+)*$/

export interface CreateMerchantFaqDraft {
  id: string
  question: string
  answer: string
}

export interface CreateMerchantDraft {
  name: string
  slug: string
  siteUrl: string
  description: string
  category: string
  logoUrl: string
  featured: boolean
  howToApplyText: string
  faq: CreateMerchantFaqDraft[]
  visible: boolean
  verificationEnabled: boolean
}

export interface CreateMerchantErrors {
  name?: string
  slug?: string
  siteUrl?: string
  description?: string
  category?: string
  logoUrl?: string
  howToApplyText?: string
  faq?: string
}

function runeLength(value: string): number {
  return Array.from(value).length
}

export function isValidMerchantLogoUrl(raw: string): boolean {
  const trimmed = raw.trim()
  if (trimmed === '' || raw.includes('\0') || runeLength(trimmed) > MAX_URL_LEN) return false
  if (!trimmed.startsWith('//') && RELATIVE_LOGO_RE.test(trimmed)) {
    return true
  }
  return isValidHttpUrl(trimmed)
}

export function createEmptyMerchantDraft(prefillName = ''): CreateMerchantDraft {
  return {
    name: prefillName.trim(),
    slug: '',
    siteUrl: '',
    description: '',
    category: 'food',
    logoUrl: '',
    featured: false,
    howToApplyText: '',
    faq: [],
    visible: true,
    verificationEnabled: true,
  }
}

export function parseHowToApplyLines(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
}

export function validateCreateMerchantDraft(
  draft: CreateMerchantDraft,
  options?: { allowedLegacyCategory?: string | null },
): CreateMerchantErrors {
  const errors: CreateMerchantErrors = {}

  const trimmedName = draft.name.trim()
  if (trimmedName === '') {
    errors.name = 'Укажите название магазина'
  } else if (draft.name.includes('\0') || runeLength(draft.name) > MAX_NAME_LEN) {
    errors.name = `Название не должно превышать ${MAX_NAME_LEN} символов`
  }

  const trimmedSlug = draft.slug.trim()
  if (trimmedSlug !== '') {
    if (draft.slug.includes('\0') || runeLength(trimmedSlug) > MAX_SLUG_LEN || !MERCHANT_SLUG_RE.test(trimmedSlug)) {
      errors.slug = 'Slug может содержать только строчные латинские буквы, цифры и дефисы (до 100 символов)'
    }
  }

  const trimmedSite = draft.siteUrl.trim()
  if (trimmedSite === '') {
    errors.siteUrl = 'Укажите адрес сайта (http:// или https://)'
  } else if (!isValidHttpUrl(draft.siteUrl)) {
    errors.siteUrl = 'Нужен абсолютный HTTP(S)-адрес без логина и пароля (до 2048 символов)'
  }

  if (draft.description.includes('\0') || runeLength(draft.description) > MAX_DESCRIPTION_LEN) {
    errors.description = `Описание не должно превышать ${MAX_DESCRIPTION_LEN} символов`
  }

  const categoryError = validateAdminCategorySlug(draft.category, {
    required: false,
    allowedLegacyCategory: options?.allowedLegacyCategory,
  })
  if (categoryError) {
    errors.category = categoryError
  }

  const trimmedLogo = draft.logoUrl.trim()
  if (trimmedLogo !== '' && !isValidMerchantLogoUrl(draft.logoUrl)) {
    errors.logoUrl = 'Укажите абсолютный HTTP(S) URL или безопасный относительный путь /brands/logo.svg'
  }

  if (draft.howToApplyText.includes('\0')) {
    errors.howToApplyText = 'Инструкция содержит недопустимый символ'
  } else {
    const steps = parseHowToApplyLines(draft.howToApplyText)
    if (steps.length > MAX_HOW_TO_APPLY_STEPS) {
      errors.howToApplyText = `Не более ${MAX_HOW_TO_APPLY_STEPS} шагов`
    } else if (steps.some((step) => runeLength(step) > MAX_HOW_TO_APPLY_STEP_LEN)) {
      errors.howToApplyText = `Каждый шаг не должен превышать ${MAX_HOW_TO_APPLY_STEP_LEN} символов`
    }
  }

  const nonEmptyFaq = draft.faq.filter((item) => item.question.trim() !== '' || item.answer.trim() !== '')
  if (nonEmptyFaq.length > MAX_FAQ_ITEMS) {
    errors.faq = `Не более ${MAX_FAQ_ITEMS} вопросов в FAQ`
  } else {
    for (const item of nonEmptyFaq) {
      if (item.question.includes('\0') || item.answer.includes('\0')) {
        errors.faq = 'Поля FAQ содержат недопустимые символы'
        break
      }
      if (item.question.trim() === '' || item.answer.trim() === '') {
        errors.faq = 'Заполните и вопрос, и ответ для каждой записи FAQ (или удалите пустую строку)'
        break
      }
      if (runeLength(item.question.trim()) > MAX_FAQ_QUESTION_LEN) {
        errors.faq = `Вопрос не должен превышать ${MAX_FAQ_QUESTION_LEN} символов`
        break
      }
      if (runeLength(item.answer.trim()) > MAX_FAQ_ANSWER_LEN) {
        errors.faq = `Ответ не должен превышать ${MAX_FAQ_ANSWER_LEN} символов`
        break
      }
    }
  }

  return errors
}

export function hasCreateMerchantErrors(errors: CreateMerchantErrors): boolean {
  return Object.values(errors).some(Boolean)
}

export function buildCreateMerchantRequest(draft: CreateMerchantDraft): CreateMerchantRequestDto {
  const slug = draft.slug.trim()
  const description = draft.description.trim()
  const category = draft.category.trim()
  const logoUrl = draft.logoUrl.trim()
  const howToApply = parseHowToApplyLines(draft.howToApplyText)
  const faq: MerchantFaqItemDto[] = draft.faq
    .filter((item) => item.question.trim() !== '' && item.answer.trim() !== '')
    .map((item) => ({
      question: item.question.trim(),
      answer: item.answer.trim(),
    }))

  return {
    name: draft.name.trim(),
    site_url: draft.siteUrl.trim(),
    ...(slug !== '' ? { slug } : {}),
    ...(description !== '' ? { description } : {}),
    ...(category !== '' ? { category } : {}),
    ...(logoUrl !== '' ? { logo_url: logoUrl } : {}),
    featured: draft.featured,
    ...(howToApply.length > 0 ? { how_to_apply: howToApply } : {}),
    ...(faq.length > 0 ? { faq } : {}),
    visible: draft.visible,
    verification_enabled: draft.verificationEnabled,
  }
}
