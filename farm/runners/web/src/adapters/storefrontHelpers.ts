import type { Locator, Page, Response } from 'playwright';
import { sanitizeUrl } from '../logger.js';
import {
  DEFAULT_TARGET_SUBTOTAL_MINOR,
  detectPageBlockingState,
  isExcludedItemTitle,
  throwIfAborted,
} from './detection.js';
import { parseDiscount, parseRubPriceToMinor } from './discountParser.js';
import { classifyRejectReason, truncateRawReason } from './reasonClassifier.js';
import type { AdapterContext, AdapterOutcome } from './types.js';

export interface ObservedPromoApiPayload {
  status: number;
  url: string;
  applied?: boolean;
  discountMinor?: number;
  discountPercent?: number;
  currency?: string;
  message?: string;
  conditionsNote?: string;
}

export interface PromoResponseObserver {
  getLatest(): ObservedPromoApiPayload | null;
  reset(): void;
  detach(): void;
}

export interface CleanupState {
  addedItems: boolean;
  promoAttempted: boolean;
}

export interface StorefrontSelectors {
  productCards: readonly string[];
  addButtons: readonly string[];
  incrementButtons: readonly string[];
  subtotal: readonly string[];
  promoToggle: readonly string[];
  checkoutEntry?: readonly string[];
  promoInput: readonly string[];
  promoApply: readonly string[];
  promoApplied: readonly string[];
  promoError: readonly string[];
  promoRemove: readonly string[];
  cartClear: readonly string[];
  retailerLinks?: readonly string[];
  categoryLinks?: readonly string[];
}

const PROMO_API_URL_PATTERN = /(promo|promocode|coupon|promotions|discount)/i;
const PROMO_LIST_NOISE_URL_PATTERN = /promocodes?-list/i;

function parseNumericRubToMinor(val: unknown): number | undefined {
  if (typeof val === 'number' && Number.isFinite(val) && val > 0) {
    return Math.round(val * 100);
  }
  if (typeof val === 'string') {
    const cleaned = val.replace(/\s+/g, '').replace(',', '.');
    const num = Number.parseFloat(cleaned);
    if (Number.isFinite(num) && num > 0) {
      return Math.round(num * 100);
    }
  }
  return undefined;
}

function extractNestedPromoObject(body: Record<string, unknown>): Record<string, unknown> | null {
  for (const key of ['promocode', 'promo', 'coupon', 'promocode_info']) {
    const val = body[key];
    if (val && typeof val === 'object' && !Array.isArray(val)) {
      return val as Record<string, unknown>;
    }
  }
  const cart = body.cart;
  if (cart && typeof cart === 'object' && !Array.isArray(cart)) {
    const nested = (cart as Record<string, unknown>).promocode;
    if (nested && typeof nested === 'object' && !Array.isArray(nested)) {
      return nested as Record<string, unknown>;
    }
  }
  return null;
}

function extractLavkaPromoDiscountMinor(body: Record<string, unknown>): number | undefined {
  const promoObj = extractNestedPromoObject(body);
  if (promoObj) {
    const directVal =
      parseNumericRubToMinor(promoObj.discount_rub) ??
      parseNumericRubToMinor(promoObj.discount_amount) ??
      parseNumericRubToMinor(promoObj.discount) ??
      parseNumericRubToMinor(promoObj.discount_value);
    if (directVal) {
      return directVal;
    }
  }

  const detailed = body.detailed_prices;
  if (Array.isArray(detailed)) {
    for (const entry of detailed) {
      if (!entry || typeof entry !== 'object') {
        continue;
      }
      const discounts = (entry as Record<string, unknown>).discounts;
      if (!Array.isArray(discounts)) {
        continue;
      }
      for (const disc of discounts) {
        if (!disc || typeof disc !== 'object') {
          continue;
        }
        const rec = disc as Record<string, unknown>;
        const dType = String(rec.type ?? rec.kind ?? '').toLowerCase();
        if (dType.includes('promo')) {
          const valObj = rec.value ?? rec.amount ?? rec.discount;
          const minor =
            valObj && typeof valObj === 'object'
              ? parseNumericRubToMinor((valObj as Record<string, unknown>).value)
              : parseNumericRubToMinor(valObj);
          if (minor) {
            return minor;
          }
        }
      }
    }
  }

  const topDiscount = body.promocode_discount ?? body.promo_discount;
  if (topDiscount && typeof topDiscount === 'object') {
    return parseNumericRubToMinor((topDiscount as Record<string, unknown>).value);
  }
  return parseNumericRubToMinor(topDiscount);
}

export function extractStructuredPromoPayload(
  url: string,
  status: number,
  body: Record<string, unknown>,
): ObservedPromoApiPayload | null {
  const payload: ObservedPromoApiPayload = { status, url: sanitizeUrl(url) };
  const nested = extractNestedPromoObject(body);
  const src = nested ?? body;

  const appliedFlag =
    typeof src.applied === 'boolean'
      ? src.applied
      : typeof src.valid === 'boolean'
        ? src.valid
        : typeof src.success === 'boolean'
          ? src.success
          : src.status === 'applied' || src.status === 'valid'
            ? true
            : src.status === 'rejected' || src.status === 'invalid' || src.status === 'error'
              ? false
              : typeof body.applied === 'boolean'
                ? body.applied
                : typeof body.valid === 'boolean'
                  ? body.valid
                  : typeof body.success === 'boolean'
                    ? body.success
                    : body.status === 'applied'
                      ? true
                      : body.status === 'rejected'
                        ? false
                        : undefined;

  if (appliedFlag !== undefined) {
    payload.applied = appliedFlag;
  }

  if (typeof src.discount_minor === 'number' && Number.isFinite(src.discount_minor) && src.discount_minor > 0) {
    payload.discountMinor = Math.round(src.discount_minor);
    payload.currency = typeof src.currency === 'string' && src.currency ? src.currency : 'RUB';
  } else if (typeof src.discount_rub === 'number' && Number.isFinite(src.discount_rub) && src.discount_rub > 0) {
    payload.discountMinor = Math.round(src.discount_rub * 100);
    payload.currency = typeof src.currency === 'string' && src.currency ? src.currency : 'RUB';
  } else if (typeof src.discount_amount === 'number' && Number.isFinite(src.discount_amount) && src.discount_amount > 0) {
    payload.discountMinor = Math.round(src.discount_amount * 100);
    payload.currency = typeof src.currency === 'string' && src.currency ? src.currency : 'RUB';
  } else if (typeof body.discount_minor === 'number' && Number.isFinite(body.discount_minor) && body.discount_minor > 0) {
    payload.discountMinor = Math.round(body.discount_minor);
    payload.currency = typeof body.currency === 'string' && body.currency ? body.currency : 'RUB';
  } else {
    const lavkaDiscountMinor = extractLavkaPromoDiscountMinor(body);
    if (lavkaDiscountMinor) {
      payload.discountMinor = lavkaDiscountMinor;
      payload.currency = 'RUB';
    }
  }

  const pctCandidate = src.discount_percent ?? src.percent ?? body.discount_percent;
  const pctNum = typeof pctCandidate === 'number' ? pctCandidate : typeof pctCandidate === 'string' ? Number.parseFloat(pctCandidate) : NaN;
  if (Number.isFinite(pctNum) && pctNum > 0 && pctNum <= 100) {
    payload.discountPercent = pctNum;
  }

  const msgCandidate =
    (typeof src.error_message === 'string' && src.error_message) ||
    (typeof src.error === 'string' && src.error) ||
    (typeof src.message === 'string' && src.message) ||
    (typeof src.reason === 'string' && src.reason) ||
    (typeof src.description === 'string' && src.description) ||
    (typeof body.error_message === 'string' && body.error_message) ||
    (typeof body.error === 'string' && body.error) ||
    (typeof body.message === 'string' && body.message) ||
    (typeof body.reason === 'string' && body.reason) ||
    (typeof body.description === 'string' && body.description) ||
    undefined;
  if (msgCandidate) {
    payload.message = msgCandidate;
  }

  const noteCandidate =
    (typeof src.conditions_note === 'string' && src.conditions_note.trim()) ||
    (typeof src.title === 'string' && src.title.trim()) ||
    (typeof body.conditions_note === 'string' && body.conditions_note.trim()) ||
    undefined;
  if (noteCandidate) {
    payload.conditionsNote = noteCandidate;
  }

  // Fallback for apply-promocode responses where Lavka returns valid=undefined with error_message or discount.
  if (payload.applied === undefined && /apply-promocode/i.test(url)) {
    if (payload.discountMinor !== undefined || payload.discountPercent !== undefined) {
      payload.applied = true;
    } else if (payload.message) {
      payload.applied = false;
    }
  }

  if (
    payload.applied === undefined &&
    payload.discountMinor === undefined &&
    payload.discountPercent === undefined &&
    !payload.message
  ) {
    return null;
  }

  return payload;
}

export function attachPromoResponseObserver(page: Page): PromoResponseObserver {
  let latest: ObservedPromoApiPayload | null = null;

  const handler = async (response: Response): Promise<void> => {
    const reqMethod = response.request().method().toUpperCase();
    if (reqMethod === 'DELETE') {
      return;
    }
    const url = response.url();
    if (!PROMO_API_URL_PATTERN.test(url) || PROMO_LIST_NOISE_URL_PATTERN.test(url)) {
      return;
    }
    const status = response.status();
    const contentType = response.headers()['content-type'] ?? '';

    // Always preserve auth/server failure HTTP status codes even when body is empty or non-JSON HTML.
    if (status >= 500 || status === 401 || status === 403) {
      let message: string | undefined;
      if (contentType.includes('application/json')) {
        try {
          const json = (await response.json()) as unknown;
          if (json && typeof json === 'object' && !Array.isArray(json)) {
            message = extractStructuredPromoPayload(url, status, json as Record<string, unknown>)?.message;
          }
        } catch {
          // Empty or unparseable error body; HTTP status is still recorded.
        }
      }
      latest = { status, url: sanitizeUrl(url), message };
      return;
    }

    if (!contentType.includes('application/json')) {
      return;
    }
    try {
      const json = (await response.json()) as unknown;
      if (json && typeof json === 'object' && !Array.isArray(json)) {
        const extracted = extractStructuredPromoPayload(
          url,
          status,
          json as Record<string, unknown>,
        );
        if (extracted) {
          latest = extracted;
        }
      }
    } catch {
      // Ignore non-JSON or aborted responses.
    }
  };

  page.on('response', handler);
  return {
    getLatest: () => latest,
    reset: () => {
      latest = null;
    },
    detach: () => {
      page.off('response', handler);
    },
  };
}

export async function findFirstVisible(
  page: Page,
  selectors: readonly string[],
  timeoutMs = 1500,
): Promise<Locator | null> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() <= deadline) {
    for (const selector of selectors) {
      const loc = page.locator(selector).first();
      try {
        if (await loc.isVisible()) {
          return loc;
        }
      } catch {
        // Ignore transient locator errors during navigation.
      }
    }
    await page.waitForTimeout(100);
  }
  return null;
}

export async function readCartSubtotalMinor(
  page: Page,
  subtotalSelectors: readonly string[],
): Promise<number> {
  for (const selector of subtotalSelectors) {
    const loc = page.locator(selector).first();
    try {
      if (await loc.isVisible()) {
        const attrVal = await loc.getAttribute('data-subtotal-minor', { timeout: 500 }).catch(() => null);
        if (attrVal) {
          const parsedAttr = Number.parseInt(attrVal, 10);
          if (Number.isFinite(parsedAttr) && parsedAttr >= 0) {
            return parsedAttr;
          }
        }
        const text = (await loc.innerText({ timeout: 500 }).catch(() => '')).trim();
        const minor = parseRubPriceToMinor(text);
        if (minor !== undefined) {
          return minor;
        }
      }
    } catch {
      // Continue trying fallback selectors.
    }
  }
  return 0;
}

export interface BasketPreparationOptions {
  ctx: AdapterContext;
  catalogUrl: string;
  cartUrl: string;
  targetSubtotalMinor: number;
  cleanupState: CleanupState;
  productCardSelectors: readonly string[];
  addButtonSelectors: readonly string[];
  incrementButtonSelectors: readonly string[];
  subtotalSelectors: readonly string[];
  retailerLinkSelectors?: readonly string[];
  categoryLinkSelectors?: readonly string[];
  dismissPopups?: (page: Page) => Promise<void>;
  maxClicks?: number;
}

async function selectHintedRetailerIfPresent(
  ctx: AdapterContext,
  retailerLinkSelectors?: readonly string[],
): Promise<void> {
  const retailerHint = ctx.basketHint.retailer?.trim();
  if (!retailerHint || isExcludedItemTitle(retailerHint) || !retailerLinkSelectors?.length) {
    return;
  }
  const needle = retailerHint.toLowerCase();
  for (const selector of retailerLinkSelectors) {
    const links = ctx.page.locator(selector);
    const count = await links.count().catch(() => 0);
    for (let i = 0; i < count; i += 1) {
      const link = links.nth(i);
      const attr = ((await link.getAttribute('data-retailer').catch(() => '')) ?? '').toLowerCase();
      const text = ((await link.innerText().catch(() => '')) ?? '').toLowerCase();
      if ((attr && attr.includes(needle)) || text.includes(needle)) {
        if (!isExcludedItemTitle(`${attr} ${text}`) && (await link.isVisible().catch(() => false))) {
          ctx.trace(`selecting hinted retailer "${retailerHint}"`);
          await link.click({ timeout: 4000 });
          await ctx.page.waitForLoadState('domcontentloaded', { timeout: 5000 }).catch(() => {});
          return;
        }
      }
    }
  }
}

const PREFERRED_GROCERY_CATEGORY_PATTERN =
  /(молоч|бакале|овощ|фрукт|хлеб|булоч|вод|напит|сыр|мяс|готов|сладк|снек|dairy|grocery|bakery|water|vegetable|milk|lavka_ctm)/i;
const SKIP_CATEGORY_HREF_PATTERN =
  /(promo|discount|cashback|sale|alcohol|tobacco|pharmacy|adult|pets|zoo|recipe|history|favourit|favorite|flower|bouquet|цвет|букет|home|house|beauty|cosmetic|toy|child|kids|stationery)/i;

async function navigateToCategoryIfNoProducts(
  ctx: AdapterContext,
  options: BasketPreparationOptions,
): Promise<void> {
  if (!options.categoryLinkSelectors?.length) {
    return;
  }
  const existingProduct = await findFirstVisible(ctx.page, options.productCardSelectors, 1500);
  if (existingProduct) {
    return;
  }

  for (const selector of options.categoryLinkSelectors) {
    const candidates = await ctx.page
      .evaluate((sel) => {
        const els = [...document.querySelectorAll(sel)].slice(0, 120);
        return els
          .map((el) => ({
            href: (el.getAttribute('href') ?? '').trim(),
            text: ((el as HTMLElement).innerText ?? el.textContent ?? '').trim().slice(0, 120),
          }))
          .filter((item) => item.href.length > 0);
      }, selector)
      .catch(() => []);

    if (candidates.length === 0) {
      continue;
    }

    let preferredHref: string | null = null;
    let fallbackHref: string | null = null;

    for (const item of candidates) {
      if (isExcludedItemTitle(`${item.text} ${item.href}`)) {
        continue;
      }
      if (SKIP_CATEGORY_HREF_PATTERN.test(item.href) || SKIP_CATEGORY_HREF_PATTERN.test(item.text)) {
        continue;
      }
      if (!preferredHref && (PREFERRED_GROCERY_CATEGORY_PATTERN.test(item.text) || PREFERRED_GROCERY_CATEGORY_PATTERN.test(item.href))) {
        preferredHref = item.href;
        break;
      }
      if (!fallbackHref) {
        fallbackHref = item.href;
      }
    }

    const chosenHref = preferredHref ?? fallbackHref;
    if (chosenHref) {
      const targetUrl = new URL(chosenHref, options.catalogUrl).toString();
      ctx.trace(`navigating into grocery category: ${sanitizeUrl(targetUrl)}`);
      await ctx.page.goto(targetUrl, { waitUntil: 'domcontentloaded', timeout: 15_000 });
      await options.dismissPopups?.(ctx.page);
      await findFirstVisible(ctx.page, options.productCardSelectors, 4000);
      return;
    }
  }
}

export async function ensureMinimumBasket(
  options: BasketPreparationOptions,
): Promise<{ addedItems: boolean; subtotalMinor: number }> {
  const { ctx, targetSubtotalMinor, cleanupState } = options;
  const maxClicks = options.maxClicks ?? 12;

  await options.dismissPopups?.(ctx.page);
  let subtotalMinor = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
  if (subtotalMinor >= targetSubtotalMinor) {
    ctx.trace(`cart already meets target subtotal (${subtotalMinor} >= ${targetSubtotalMinor})`);
    return { addedItems: cleanupState.addedItems, subtotalMinor };
  }

  throwIfAborted(ctx.signal);
  ctx.trace(`preparing baseline basket toward target=${targetSubtotalMinor} minor`);
  const currentPath = (() => {
    try {
      return new URL(ctx.page.url()).pathname;
    } catch {
      return '';
    }
  })();
  const catalogPath = new URL(options.catalogUrl).pathname;
  if (currentPath !== catalogPath) {
    await ctx.page.goto(options.catalogUrl, { waitUntil: 'domcontentloaded', timeout: 15_000 });
  }

  await options.dismissPopups?.(ctx.page);
  await selectHintedRetailerIfPresent(ctx, options.retailerLinkSelectors);
  await navigateToCategoryIfNoProducts(ctx, options);

  const categoryHint = ctx.basketHint.category?.trim().toLowerCase();
  let clicks = 0;

  // Locate eligible non-excluded product cards; prioritize non-discounted cards and basketHint.category
  // when provided, while always enforcing §1.8 exclusions.
  for (const cardSelector of options.productCardSelectors) {
    const cards = ctx.page.locator(cardSelector);
    const count = await cards.count().catch(() => 0);
    if (count === 0) {
      continue;
    }

    const cardMeta = await ctx.page
      .evaluate((sel) => {
        const els = [...document.querySelectorAll(sel)].slice(0, 40);
        return els.map((el, idx) => {
          const rect = el.getBoundingClientRect();
          return {
            idx,
            titleText: ((el as HTMLElement).innerText ?? el.textContent ?? '').trim().slice(0, 200),
            categoryAttr: el.getAttribute('data-category') ?? '',
            hasOldPrice: Boolean(el.querySelector('[data-testid="price-old-text"]')),
            visible: rect.width > 0 && rect.height > 0,
          };
        });
      }, cardSelector)
      .catch(() => []);

    const preferredRegularIndices: number[] = [];
    const regularIndices: number[] = [];
    const fallbackIndices: number[] = [];

    for (const item of cardMeta) {
      if (!item.visible) {
        continue;
      }
      if (isExcludedItemTitle(`${item.titleText} ${item.categoryAttr}`)) {
        ctx.trace(`skipping excluded product card #${item.idx}`);
        continue;
      }
      const matchesHint =
        Boolean(categoryHint) &&
        (item.categoryAttr.toLowerCase().includes(categoryHint!) ||
          item.titleText.toLowerCase().includes(categoryHint!));
      if (matchesHint && !item.hasOldPrice) {
        preferredRegularIndices.push(item.idx);
      } else if (!item.hasOldPrice) {
        regularIndices.push(item.idx);
      } else {
        fallbackIndices.push(item.idx);
      }
    }

    const orderedIndices = [...preferredRegularIndices, ...regularIndices, ...fallbackIndices];
    for (const idx of orderedIndices) {
      if (clicks >= maxClicks) {
        break;
      }
      throwIfAborted(ctx.signal);
      const card = cards.nth(idx);

      for (const addSel of options.addButtonSelectors) {
        const addBtn = card.locator(addSel).first();
        if (await addBtn.isVisible().catch(() => false)) {
          try {
            await addBtn.click({ timeout: 4000 });
          } catch {
            await options.dismissPopups?.(ctx.page);
            await addBtn.click({ timeout: 4000 }).catch(() => {});
          }
          // Mark immediately in shared tracker so finally cleanup ALWAYS runs even if a later step throws.
          cleanupState.addedItems = true;
          clicks += 1;
          await ctx.page.waitForTimeout(450);
          await options.dismissPopups?.(ctx.page);
          break;
        }
      }

      subtotalMinor = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
      if (subtotalMinor >= targetSubtotalMinor) {
        break;
      }

      while (subtotalMinor < targetSubtotalMinor && clicks < maxClicks) {
        throwIfAborted(ctx.signal);
        let incremented = false;
        for (const incSel of options.incrementButtonSelectors) {
          const incBtn = card.locator(incSel).first();
          if (await incBtn.isVisible().catch(() => false)) {
            try {
              await incBtn.click({ timeout: 4000 });
            } catch {
              await options.dismissPopups?.(ctx.page);
              await incBtn.click({ timeout: 4000 }).catch(() => {});
            }
            cleanupState.addedItems = true;
            clicks += 1;
            incremented = true;
            await ctx.page.waitForTimeout(400);
            break;
          }
        }
        if (!incremented) {
          break;
        }
        const nextSubtotal = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
        if (subtotalMinor > 0 && nextSubtotal <= subtotalMinor) {
          break;
        }
        if (nextSubtotal === 0 && clicks >= 4) {
          break;
        }
        subtotalMinor = nextSubtotal;
      }

      if (subtotalMinor >= targetSubtotalMinor) {
        break;
      }
    }

    if (cleanupState.addedItems) {
      break;
    }
  }

  // Navigate to cart screen and re-read subtotal.
  await ctx.page.goto(options.cartUrl, { waitUntil: 'domcontentloaded', timeout: 15_000 });
  await options.dismissPopups?.(ctx.page);
  await findFirstVisible(ctx.page, options.subtotalSelectors, 2500);
  subtotalMinor = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
  ctx.trace(
    `cart ready after basket prep: subtotal=${subtotalMinor}, addedItems=${cleanupState.addedItems}`,
  );
  return { addedItems: cleanupState.addedItems, subtotalMinor };
}

export async function interpretPromoResult(
  page: Page,
  observer: PromoResponseObserver,
  appliedSelectors: readonly string[],
  errorSelectors: readonly string[],
  subtotalMinor: number,
): Promise<AdapterOutcome | null> {
  const apiPayload = observer.getLatest();
  if (apiPayload && apiPayload.status >= 500) {
    return {
      outcome: 'inconclusive',
      inconclusiveReason: 'shop_unavailable',
      sessionHealth: 'ok',
      rawReason: `Promo API returned HTTP ${apiPayload.status}`,
    };
  }
  if (apiPayload && (apiPayload.status === 401 || apiPayload.status === 403)) {
    return {
      outcome: 'inconclusive',
      inconclusiveReason: 'needs_reauth',
      sessionHealth: 'needs_reauth',
      rawReason: `Promo API returned HTTP ${apiPayload.status}`,
    };
  }

  const errorEl = await findFirstVisible(page, errorSelectors, 400);
  const errorApi = observer.getLatest() ?? apiPayload;
  if (errorEl || errorApi?.applied === false) {
    const domError = errorEl ? (await errorEl.innerText().catch(() => '')).trim() : '';
    const rawMsg = domError || errorApi?.message || 'Промокод отклонён магазином';
    const classified = classifyRejectReason(rawMsg);
    return {
      outcome: 'rejected',
      sessionHealth: 'ok',
      rejectReason: classified.rejectReason,
      rawReason: classified.rawReason,
    };
  }

  const appliedEl = await findFirstVisible(page, appliedSelectors, 400);
  const appliedApi = observer.getLatest() ?? errorApi;
  if (appliedEl || appliedApi?.applied === true) {
    const domText = appliedEl ? (await appliedEl.innerText().catch(() => '')).trim() : '';
    const parsedFromDom = parseDiscount(`${domText} ${appliedApi?.message ?? ''}`);
    const discountMinor = appliedApi?.discountMinor ?? parsedFromDom.discountMinor;
    const discountPercent = appliedApi?.discountPercent ?? parsedFromDom.discountPercent;
    const currency =
      appliedApi?.currency ?? (discountMinor !== undefined ? (parsedFromDom.currency ?? 'RUB') : undefined);

    const noteParts: string[] = [];
    if (appliedApi?.conditionsNote) {
      noteParts.push(appliedApi.conditionsNote);
    } else if (parsedFromDom.appliedConditionsNote) {
      noteParts.push(parsedFromDom.appliedConditionsNote);
    } else if (domText) {
      noteParts.push(truncateRawReason(domText));
    }
    if (subtotalMinor > 0) {
      noteParts.push(`Корзина ${Math.round(subtotalMinor / 100)} ₽`);
    }

    return {
      outcome: 'applied',
      sessionHealth: 'ok',
      discountMinor,
      currency,
      discountPercent,
      appliedConditionsNote: noteParts.length > 0 ? noteParts.join(' · ') : undefined,
    };
  }

  return null;
}

export async function runBoundedCartCleanup(options: {
  page: Page;
  cartUrl: string;
  cleanupState: CleanupState;
  removePromoSelectors: readonly string[];
  clearCartSelectors: readonly string[];
  ctx: AdapterContext;
}): Promise<void> {
  const { page, cartUrl, cleanupState, removePromoSelectors, clearCartSelectors, ctx } = options;
  if (page.isClosed()) {
    return;
  }

  if (cleanupState.promoAttempted) {
    try {
      const removeBtn = await findFirstVisible(page, removePromoSelectors, 1200);
      if (removeBtn) {
        ctx.trace('cleanup: removing applied promo code');
        await removeBtn.click({ timeout: 3000 });
        await page.waitForTimeout(350);
      }
    } catch (err) {
      ctx.logger.warn('cleanup: failed to remove promo code', {
        merchant_slug: ctx.merchantSlug,
        error: err,
      });
    }
  }

  if (cleanupState.addedItems) {
    try {
      let clearBtn = await findFirstVisible(page, clearCartSelectors, 1000);
      if (!clearBtn) {
        // If an error happened on the catalog page after adding items, navigate to cart to clear.
        await page.goto(cartUrl, { waitUntil: 'domcontentloaded', timeout: 4000 }).catch(() => {});
        clearBtn = await findFirstVisible(page, clearCartSelectors, 1200);
      }
      if (clearBtn) {
        ctx.trace('cleanup: clearing test basket items');
        await clearBtn.click({ timeout: 3000 });
        await page.waitForTimeout(350);
        const confirmClear = page
          .locator('[role="dialog"] button:has-text("Очистить"), [data-testid="modal"] button:has-text("Очистить"), [role="dialog"] button:has-text("Да")')
          .first();
        if (await confirmClear.isVisible().catch(() => false)) {
          await confirmClear.click({ timeout: 2000 }).catch(() => {});
          await page.waitForTimeout(350);
        }
      }
    } catch (err) {
      ctx.logger.warn('cleanup: failed to clear added basket items', {
        merchant_slug: ctx.merchantSlug,
        error: err,
      });
    }
  }
}

export interface StorefrontFlowConfig {
  merchantLabel: string;
  baseUrl: string;
  selectors: StorefrontSelectors;
  detectNeedsReauth(page: Page): Promise<boolean>;
  afterNavigate?(ctx: AdapterContext, stage: 'home' | 'cart'): Promise<AdapterOutcome | null>;
  dismissPopups?(page: Page): Promise<void>;
}

async function traceCartDiagnosticDom(ctx: AdapterContext): Promise<void> {
  try {
    const diag = await ctx.page.evaluate(() => {
      const testids = [...new Set([...document.querySelectorAll('[data-testid]')].map((e) => e.getAttribute('data-testid')).filter(Boolean))].slice(0, 40);
      const inputs = [...document.querySelectorAll('input')].slice(0, 12).map((i) => ({
        name: i.name || undefined,
        testid: i.getAttribute('data-testid') || undefined,
      }));
      const promoButtons = [...document.querySelectorAll('button')]
        .filter((b) => /промокод|примен|очист|удал|сброс|promo|clear/i.test(`${b.innerText || ''} ${b.getAttribute('data-testid') || ''}`))
        .slice(0, 12)
        .map((b) => ({
          text: (b.innerText || '').trim().slice(0, 40),
          testid: b.getAttribute('data-testid') || undefined,
        }));
      return { url: location.pathname, testids, inputs, promoButtons };
    });
    ctx.trace(`cart dom diag: ${JSON.stringify(diag)}`);
  } catch {
    // Best-effort diagnostics only.
  }
}

async function finishWithPreCleanupScreenshot(
  ctx: AdapterContext,
  outcome: AdapterOutcome,
): Promise<AdapterOutcome> {
  if (outcome.outcome === 'inconclusive') {
    await ctx.captureDiagnosticScreenshot(outcome.inconclusiveReason ?? 'inconclusive');
  }
  return outcome;
}

export async function runStorefrontPromoCheck(
  ctx: AdapterContext,
  config: StorefrontFlowConfig,
): Promise<AdapterOutcome> {
  const baseUrl = config.baseUrl.replace(/\/$/, '');
  const cartUrl = `${baseUrl}/cart`;
  const targetSubtotal = ctx.basketHint.minOrderMinor ?? DEFAULT_TARGET_SUBTOTAL_MINOR;
  const observer = attachPromoResponseObserver(ctx.page);
  const cleanupState: CleanupState = { addedItems: false, promoAttempted: false };

  try {
    throwIfAborted(ctx.signal);
    ctx.trace(`opening ${config.merchantLabel} storefront (${ctx.platform})`);
    const homeResp = await ctx.page.goto(`${baseUrl}/`, {
      waitUntil: 'domcontentloaded',
      timeout: 15_000,
    });

    if (config.afterNavigate) {
      const postHome = await config.afterNavigate(ctx, 'home');
      if (postHome) {
        return await finishWithPreCleanupScreenshot(ctx, postHome);
      }
    }

    const blockedHome = await detectPageBlockingState(ctx.page, homeResp?.status());
    if (blockedHome) {
      return await finishWithPreCleanupScreenshot(ctx, blockedHome);
    }
    if (await config.detectNeedsReauth(ctx.page)) {
      return await finishWithPreCleanupScreenshot(ctx, {
        outcome: 'inconclusive',
        inconclusiveReason: 'needs_reauth',
        sessionHealth: 'needs_reauth',
        rawReason: `${config.merchantLabel} login required on storefront`,
      });
    }

    // Open cart first to inspect whether a reusable baseline basket already exists.
    throwIfAborted(ctx.signal);
    const cartResp = await ctx.page.goto(cartUrl, {
      waitUntil: 'domcontentloaded',
      timeout: 15_000,
    });

    if (config.afterNavigate) {
      const postCart = await config.afterNavigate(ctx, 'cart');
      if (postCart) {
        return await finishWithPreCleanupScreenshot(ctx, postCart);
      }
    }

    const blockedCart = await detectPageBlockingState(ctx.page, cartResp?.status());
    if (blockedCart) {
      return await finishWithPreCleanupScreenshot(ctx, blockedCart);
    }
    if (await config.detectNeedsReauth(ctx.page)) {
      return await finishWithPreCleanupScreenshot(ctx, {
        outcome: 'inconclusive',
        inconclusiveReason: 'needs_reauth',
        sessionHealth: 'needs_reauth',
        rawReason: `${config.merchantLabel} login wall detected on cart screen`,
      });
    }

    const basket = await ensureMinimumBasket({
      ctx,
      catalogUrl: `${baseUrl}/`,
      cartUrl,
      targetSubtotalMinor: targetSubtotal,
      cleanupState,
      productCardSelectors: config.selectors.productCards,
      addButtonSelectors: config.selectors.addButtons,
      incrementButtonSelectors: config.selectors.incrementButtons,
      subtotalSelectors: config.selectors.subtotal,
      retailerLinkSelectors: config.selectors.retailerLinks,
      categoryLinkSelectors: config.selectors.categoryLinks,
      dismissPopups: config.dismissPopups,
    });

    const blockedAfterBasket = await detectPageBlockingState(ctx.page);
    if (blockedAfterBasket) {
      return await finishWithPreCleanupScreenshot(ctx, blockedAfterBasket);
    }
    if (await config.detectNeedsReauth(ctx.page)) {
      return await finishWithPreCleanupScreenshot(ctx, {
        outcome: 'inconclusive',
        inconclusiveReason: 'needs_reauth',
        sessionHealth: 'needs_reauth',
        rawReason: `${config.merchantLabel} session unauthenticated before promo entry`,
      });
    }

    let promoInput = await findFirstVisible(ctx.page, config.selectors.promoInput, 1200);
    if (!promoInput && config.selectors.checkoutEntry?.length) {
      const checkoutBtn = await findFirstVisible(ctx.page, config.selectors.checkoutEntry, 1500);
      if (checkoutBtn) {
        ctx.trace(`opening pre-payment checkout screen on ${config.merchantLabel} to reach promo code field`);
        await checkoutBtn.click({ timeout: 4000 });
        await ctx.page.waitForLoadState('domcontentloaded', { timeout: 10_000 }).catch(() => {});
        await ctx.page.waitForTimeout(2000);
        await config.dismissPopups?.(ctx.page);
        promoInput = await findFirstVisible(ctx.page, config.selectors.promoInput, 2000);
      }
    }
    if (!promoInput) {
      const toggle = await findFirstVisible(ctx.page, config.selectors.promoToggle, 1500);
      if (toggle) {
        await toggle.click({ timeout: 3000 });
        promoInput = await findFirstVisible(ctx.page, config.selectors.promoInput, 2000);
      }
    }

    if (!promoInput) {
      if (await config.detectNeedsReauth(ctx.page)) {
        return await finishWithPreCleanupScreenshot(ctx, {
          outcome: 'inconclusive',
          inconclusiveReason: 'needs_reauth',
          sessionHealth: 'needs_reauth',
          rawReason: `${config.merchantLabel} requires login to reveal promo code field`,
        });
      }
      await traceCartDiagnosticDom(ctx);
      return await finishWithPreCleanupScreenshot(ctx, {
        outcome: 'inconclusive',
        inconclusiveReason: 'internal_error',
        sessionHealth: 'ok',
        rawReason: `Promo code input not found on ${config.merchantLabel} cart page`,
      });
    }

    const applyBtn = await findFirstVisible(ctx.page, config.selectors.promoApply, 2000);
    if (!applyBtn) {
      await traceCartDiagnosticDom(ctx);
      return await finishWithPreCleanupScreenshot(ctx, {
        outcome: 'inconclusive',
        inconclusiveReason: 'internal_error',
        sessionHealth: 'ok',
        rawReason: `Promo code apply button not found on ${config.merchantLabel} cart page`,
      });
    }

    const seenPromoApplyApis: string[] = [];
    const applyResponseLogger = (response: Response): void => {
      const method = response.request().method().toUpperCase();
      if (method !== 'POST' && method !== 'PUT' && method !== 'PATCH') {
        return;
      }
      const url = sanitizeUrl(response.url());
      if (seenPromoApplyApis.length < 10) {
        seenPromoApplyApis.push(`${method} ${response.status()} ${url}`);
      }
    };
    ctx.page.on('response', applyResponseLogger);

    throwIfAborted(ctx.signal);
    observer.reset();
    ctx.trace(`entering promo code on ${config.merchantLabel} cart (strictly before checkout/payment)`);
    await promoInput.fill(ctx.code, { timeout: 4000 });
    cleanupState.promoAttempted = true;
    await applyBtn.click({ timeout: 4000 });

    const waitDeadline = Date.now() + 6000;
    try {
      while (Date.now() < waitDeadline) {
        throwIfAborted(ctx.signal);

        const blocking = await detectPageBlockingState(ctx.page);
        if (blocking) {
          return await finishWithPreCleanupScreenshot(ctx, blocking);
        }
        if (await config.detectNeedsReauth(ctx.page)) {
          return await finishWithPreCleanupScreenshot(ctx, {
            outcome: 'inconclusive',
            inconclusiveReason: 'needs_reauth',
            sessionHealth: 'needs_reauth',
            rawReason: `${config.merchantLabel} requested authentication during promo apply`,
          });
        }

        const interpreted = await interpretPromoResult(
          ctx.page,
          observer,
          config.selectors.promoApplied,
          config.selectors.promoError,
          basket.subtotalMinor,
        );
        if (interpreted) {
          return await finishWithPreCleanupScreenshot(ctx, interpreted);
        }

        await ctx.page.waitForTimeout(200);
      }
    } finally {
      ctx.page.off('response', applyResponseLogger);
    }

    if (seenPromoApplyApis.length > 0) {
      ctx.trace(`promo apply responses: ${seenPromoApplyApis.join(' | ')}`);
    }
    await traceCartDiagnosticDom(ctx);
    return await finishWithPreCleanupScreenshot(ctx, {
      outcome: 'inconclusive',
      inconclusiveReason: 'timeout',
      sessionHealth: 'ok',
      rawReason: `Timed out waiting for ${config.merchantLabel} promo application response`,
    });
  } catch (err) {
    // Capture diagnostic screenshot BEFORE finally cleanup mutates the page DOM.
    await ctx.captureDiagnosticScreenshot(ctx.signal.aborted ? 'timeout' : 'internal_error');
    throw err;
  } finally {
    observer.detach();
    // Mandatory ADR-09 §2.2 cleanup: always clear applied promo and any added test items.
    await runBoundedCartCleanup({
      page: ctx.page,
      cartUrl,
      cleanupState,
      removePromoSelectors: config.selectors.promoRemove,
      clearCartSelectors: config.selectors.cartClear,
      ctx,
    });
  }
}
