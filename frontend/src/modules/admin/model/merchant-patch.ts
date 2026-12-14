import type { MerchantPatchDto } from '../api/admin.dto.ts'
import type { AdminMerchant } from './admin.ts'

const MAX_NAME_LEN = 200
const MAX_URL_LEN = 2048
const MAX_DESCRIPTION_LEN = 4000

export interface MerchantEditDraft {
  name: string
  siteUrl: string
  description: string
}

export interface MerchantEditErrors {
  name?: string
  siteUrl?: string
  description?: string
}

export function merchantToDraft(merchant: Pick<AdminMerchant, 'name' | 'siteUrl' | 'description'>): MerchantEditDraft {
  return {
    name: merchant.name,
    siteUrl: merchant.siteUrl,
    description: merchant.description ?? '',
  }
}

function runeLength(value: string): number {
  return Array.from(value).length
}

export function isValidHttpUrl(raw: string): boolean {
  if (raw.includes('\0') || raw.includes('\\') || runeLength(raw) > MAX_URL_LEN) return false
  const trimmed = raw.trim()
  if (trimmed === '') return false
  try {
    const parsed = new URL(trimmed)
    return (
      (parsed.protocol === 'http:' || parsed.protocol === 'https:') &&
      parsed.hostname !== '' &&
      parsed.username === '' &&
      parsed.password === ''
    )
  } catch {
    return false
  }
}

export function validateMerchantDraft(draft: MerchantEditDraft): MerchantEditErrors {
  const errors: MerchantEditErrors = {}

  const trimmedName = draft.name.trim()
  if (trimmedName === '') {
    errors.name = 'Укажите название магазина'
  } else if (draft.name.includes('\0') || runeLength(draft.name) > MAX_NAME_LEN) {
    errors.name = `Название не должно превышать ${MAX_NAME_LEN} символов`
  }

  const trimmedUrl = draft.siteUrl.trim()
  if (trimmedUrl === '') {
    errors.siteUrl = 'Укажите адрес сайта (http:// или https://)'
  } else if (!isValidHttpUrl(draft.siteUrl)) {
    errors.siteUrl = 'Нужен абсолютный HTTP(S)-адрес без логина и пароля (до 2048 символов)'
  }

  if (draft.description.includes('\0') || runeLength(draft.description) > MAX_DESCRIPTION_LEN) {
    errors.description = `Описание не должно превышать ${MAX_DESCRIPTION_LEN} символов`
  }

  return errors
}

export function hasMerchantEditErrors(errors: MerchantEditErrors): boolean {
  return Boolean(errors.name || errors.siteUrl || errors.description)
}

export function buildMerchantPatch(
  initial: Pick<AdminMerchant, 'name' | 'siteUrl' | 'description'>,
  draft: MerchantEditDraft,
): MerchantPatchDto | null {
  const patch: Partial<MerchantPatchDto> = {}

  const nextName = draft.name.trim()
  if (nextName !== initial.name) {
    patch.name = nextName
  }

  const nextUrl = draft.siteUrl.trim()
  if (nextUrl !== initial.siteUrl) {
    patch.site_url = nextUrl
  }

  const initialDesc = initial.description ?? ''
  if (draft.description !== initialDesc) {
    patch.description = draft.description.trim() === '' ? null : draft.description
  }

  if (patch.name === undefined && patch.site_url === undefined && patch.description === undefined) {
    return null
  }
  return patch as MerchantPatchDto
}
