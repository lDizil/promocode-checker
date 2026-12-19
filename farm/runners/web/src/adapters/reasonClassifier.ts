import { FARM_LIMITS, type RejectReason } from '../types.js';

export interface ClassifiedRejection {
  rejectReason: RejectReason;
  rawReason: string;
}

interface ReasonRule {
  reason: RejectReason;
  patterns: readonly RegExp[];
}

// Specific rules MUST precede broad expired/invalid rules so messages like
// "не действует в вашем регионе" or "не действует на выбранные товары" classify accurately.
// Always use Unicode property escapes (\p{L}) because JS \w matches ASCII only.
const REJECT_REASON_RULES: readonly ReasonRule[] = [
  {
    reason: 'new_customers',
    patterns: [
      /только\s+(?:на|для)\s+перв\p{L}*\s+заказ/iu,
      /на\s+перв\p{L}*\s+заказ/iu,
      /для\s+нов\p{L}*\s+(?:пользовател|клиент|покупател)/iu,
      /вы\s+уже\s+(?:делали|совершали|оформляли)\s+заказ/iu,
      /уже\s+был\p{L}*\s+заказ/iu,
      /доступен\s+только\s+новым/iu,
      /first\s+order\s+only|new\s+customers?\s+only/iu,
    ],
  },
  {
    reason: 'min_order',
    patterns: [
      /минимальн\p{L}*\s+сумм/iu,
      /минимальн\p{L}*\s+заказ/iu,
      /добавьте\s+(?:товар\p{L}*\s+|ещё\s+|еще\s+)?на\s+\d/iu,
      /недостаточн\p{L}*\s+сумм/iu,
      /сумм\p{L}*\s+(?:заказа|корзины)\s+(?:меньше|ниже|должна\s+быть)/iu,
      /не\s+хватает\s+.*?(?:до|₽|руб)/iu,
      /действует\s+при\s+заказе\s+от\s+\d/iu,
      /заказ\p{L}*\s+от\s+\d[\d\s\u00a0\u202f]*(?:₽|руб)/iu,
      /(?:^|[^\p{L}\p{N}])от\s+\d[\d\s\u00a0\u202f]*(?:₽|руб)/iu,
      /minimum\s+order/iu,
    ],
  },
  {
    reason: 'region_unavailable',
    patterns: [
      /не\s+действует\s+в\s+вашем\s+(?:регионе|городе|районе)/iu,
      /недоступ\p{L}*\s+в\s+вашем\s+(?:регионе|городе)/iu,
      /не\s+действует\s+по\s+(?:вашему|выбранному|этому)\s+адрес/iu,
      /друг\p{L}*\s+(?:адрес|город|регион)/iu,
      /только\s+в\s+выбранн\p{L}*\s+(?:городах|регионах)/iu,
      /region\s+unavailable|not\s+available\s+in\s+your\s+(?:region|city)/iu,
    ],
  },
  {
    reason: 'not_stackable',
    patterns: [
      /не\s+суммируется/iu,
      /уже\s+примен[её]н\p{L}*\s+друг\p{L}*\s+(?:скидк|промокод|акци)/iu,
      /нельзя\s+(?:совмещать|использовать\s+вместе)/iu,
      /уже\s+используется\s+другой\s+промокод/iu,
      /cannot\s+be\s+combined|not\s+stackable/iu,
    ],
  },
  {
    reason: 'smaller_discount',
    patterns: [
      /текущ\p{L}*\s+скидк\p{L}*\s+выгодн/iu,
      /меньше\s+текущ/iu,
      /более\s+выгодн\p{L}*\s+(?:скидк|промокод)/iu,
      /скидк\p{L}*\s+меньше/iu,
      /smaller\s+discount|better\s+discount\s+already\s+applied/iu,
    ],
  },
  {
    reason: 'products',
    patterns: [
      /не\s+действует\s+на\s+(?:выбранн\p{L}*|эт\p{L}*|данн\p{L}*)?\s*товар/iu,
      /не\s+распространяется\s+на\s+(?:выбранн\p{L}*|эт\p{L}*)?\s*товар/iu,
      /исключ[её]н/iu,
      /только\s+на\s+(?:категори|определ[её]нн\p{L}*\s+товар|товары\s+из)/iu,
      /нет\s+подходящ\p{L}*\s+товар/iu,
      /добавьте\s+товар\p{L}*\s+из\s+(?:акци|категори|подборк)/iu,
      /не\s+действует\s+в\s+этом\s+магазине/iu,
      /ретейлер\s+не\s+участвует|магазин\s+не\s+участвует/iu,
      /excluded\s+products?|no\s+eligible\s+items/iu,
    ],
  },
  {
    reason: 'expired',
    patterns: [
      /ист[её]к/iu,
      /закончил(?:ся|ось|ась|ись)/iu,
      /срок\s+действия/iu,
      /недействител/iu,
      /не\s+найден/iu,
      /не\s+существует/iu,
      /такого\s+промокода\s+нет/iu,
      /неверн\p{L}*\s+промокод/iu,
      /уже\s+использован/iu,
      /лимит\s+(?:активац|использован)/iu,
      /акция\s+завершен/iu,
      /исчерпан/iu,
      /больше\s+не\s+действует/iu,
      /промокод\s+не\s+действует/iu,
      /expired|invalid\s+(?:promo|coupon)|not\s+found|already\s+used|usage\s+limit/iu,
    ],
  },
];

export function truncateRawReason(raw: string): string {
  const normalized = raw.replace(/\s+/g, ' ').trim();
  if (normalized.length <= FARM_LIMITS.MAX_RAW_REASON_CHARS) {
    return normalized;
  }
  return `${normalized.slice(0, FARM_LIMITS.MAX_RAW_REASON_CHARS - 1)}…`;
}

export function classifyRejectReason(rawMessage: string): ClassifiedRejection {
  const rawReason = truncateRawReason(rawMessage);
  if (!rawReason) {
    return { rejectReason: 'other', rawReason: '' };
  }
  for (const rule of REJECT_REASON_RULES) {
    for (const pattern of rule.patterns) {
      if (pattern.test(rawReason)) {
        return { rejectReason: rule.reason, rawReason };
      }
    }
  }
  return { rejectReason: 'other', rawReason };
}
