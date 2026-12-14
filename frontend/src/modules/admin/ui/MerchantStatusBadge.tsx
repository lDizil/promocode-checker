import { Tag } from '@/common/ui/Tag/index.ts'

import type { AdminMerchant } from '../model/admin.ts'

export interface MerchantStatusBadgeProps {
  merchant: Pick<AdminMerchant, 'visibilityStatus'>
}

export function MerchantStatusBadge({ merchant }: MerchantStatusBadgeProps) {
  if (merchant.visibilityStatus === 'visible') return <Tag tone="success">Виден</Tag>
  if (merchant.visibilityStatus === 'hidden') return <Tag tone="warning">Скрыт</Tag>
  return <Tag tone="neutral">В архиве</Tag>
}
