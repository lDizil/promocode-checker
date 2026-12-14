import type { MerchantDto, MerchantSummaryDto } from '../api/merchant.dto.ts'

export interface Merchant {
  slug: string
  name: string
  logoUrl: string | null
  siteUrl: string
  description: string | null
  category: string
  categorySlug: string
  updatedAt: Date | null
  howToApply: string[]
  faq: { question: string; answer: string }[]
  lastWorkingCodeAt: Date | null
  verificationEnabled?: boolean
  verificationMessage?: string | null
}

export interface MerchantSummary {
  slug: string
  name: string
  logoUrl: string | null
  category: string
  categorySlug: string
  offerCount: number
  featured: boolean
}

export function toMerchant(dto: MerchantDto): Merchant {
  return {
    slug: dto.slug,
    name: dto.name,
    logoUrl: dto.logo_url,
    siteUrl: dto.site_url,
    description: dto.description,
    category: dto.category,
    categorySlug: dto.category_slug,
    updatedAt: dto.updated_at === null ? null : new Date(dto.updated_at),
    howToApply: dto.how_to_apply,
    faq: dto.faq,
    lastWorkingCodeAt: dto.last_working_code_at === null ? null : new Date(dto.last_working_code_at),
    verificationEnabled: dto.verification_enabled,
    verificationMessage: dto.verification_message,
  }
}

export function toMerchantSummary(dto: MerchantSummaryDto): MerchantSummary {
  return {
    slug: dto.slug,
    name: dto.name,
    logoUrl: dto.logo_url,
    category: dto.category,
    categorySlug: dto.category_slug,
    offerCount: dto.offer_count,
    featured: dto.featured,
  }
}
