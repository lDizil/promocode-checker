export interface ParsedDiscount {
  discountMinor?: number;
  currency?: string;
  discountPercent?: number;
  appliedConditionsNote?: string;
}

const MIN_ORDER_CLAUSE_PATTERN =
  /(?:^|[^\p{L}\p{N}])от\s+\d[\d\s\u00a0\u202f]*(?:[.,]\d{1,2})?\s*(?:₽|руб\.?|р\.)/giu;
const RUB_AMOUNT_PATTERN =
  /(?:[-−–]\s*)?(\d{1,3}(?:[\s\u00a0\u202f]\d{3})+|\d+)(?:[.,](\d{1,2}))?\s*(?:₽|руб(?:лей|ля)?\.?|р\.(?![\p{L}\p{N}]))/iu;
const PERCENT_PATTERN = /(?:[-−–]\s*)?(\d{1,2}(?:[.,]\d{1,2})?|100)\s*%/;
const FREE_DELIVERY_PATTERN = /бесплатн[\p{L}]*\s+доставк[\p{L}]*|free\s+delivery/iu;

function parseNumberParts(intPart: string, fracPart?: string): number {
  const digits = intPart.replace(/[\s\u00a0\u202f]/g, '');
  const major = Number.parseInt(digits, 10);
  if (!Number.isFinite(major)) {
    return NaN;
  }
  if (!fracPart) {
    return major * 100;
  }
  const normalizedFrac = fracPart.length === 1 ? `${fracPart}0` : fracPart.slice(0, 2);
  const minor = Number.parseInt(normalizedFrac, 10);
  return major * 100 + (Number.isFinite(minor) ? minor : 0);
}

export function parseRubPriceToMinor(text: string): number | undefined {
  const match = RUB_AMOUNT_PATTERN.exec(text);
  if (!match || !match[1]) {
    return undefined;
  }
  const minor = parseNumberParts(match[1], match[2]);
  if (!Number.isFinite(minor) || minor < 0) {
    return undefined;
  }
  return minor;
}

export function parseDiscount(text: string): ParsedDiscount {
  const cleaned = text.trim();
  if (!cleaned) {
    return {};
  }

  const result: ParsedDiscount = {};

  // Strip "от 1500 ₽" minimum-order clauses before extracting the discount amount
  // so we never mistake the order threshold for the discount value.
  const withoutMinOrder = cleaned.replace(MIN_ORDER_CLAUSE_PATTERN, ' ');

  const amountMatch = RUB_AMOUNT_PATTERN.exec(withoutMinOrder);
  if (amountMatch && amountMatch[1]) {
    const minor = parseNumberParts(amountMatch[1], amountMatch[2]);
    if (Number.isFinite(minor) && minor > 0) {
      result.discountMinor = minor;
      result.currency = 'RUB';
    }
  }

  const pctMatch = PERCENT_PATTERN.exec(withoutMinOrder);
  if (pctMatch && pctMatch[1]) {
    const pct = Number.parseFloat(pctMatch[1].replace(',', '.'));
    if (Number.isFinite(pct) && pct > 0 && pct <= 100) {
      result.discountPercent = pct;
    }
  }

  if (FREE_DELIVERY_PATTERN.test(cleaned)) {
    result.appliedConditionsNote = 'Бесплатная доставка';
  }

  return result;
}
