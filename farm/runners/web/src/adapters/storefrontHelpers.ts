import type { Locator, Page, Response } from 'playwright';
import { sanitizeUrl } from '../logger.js';
import { isExcludedItemTitle, throwIfAborted } from './detection.js';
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

const PROMO_API_URL_PATTERN = /(promo|promocode|coupon|promotions|discount)/i;

function extractStructuredPromoPayload(
  url: string,
  status: number,
  body: Record<string, unknown>,
): ObservedPromoApiPayload | null {
  const payload: ObservedPromoApiPayload = { status, url: sanitizeUrl(url) };

  const appliedFlag =
    typeof body.applied === 'boolean'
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

  if (typeof body.discount_minor === 'number' && Number.isFinite(body.discount_minor) && body.discount_minor > 0) {
    payload.discountMinor = Math.round(body.discount_minor);
    payload.currency = typeof body.currency === 'string' && body.currency ? body.currency : 'RUB';
  } else if (typeof body.discount_rub === 'number' && Number.isFinite(body.discount_rub) && body.discount_rub > 0) {
    payload.discountMinor = Math.round(body.discount_rub * 100);
    payload.currency = typeof body.currency === 'string' && body.currency ? body.currency : 'RUB';
  } else if (typeof body.discount_amount === 'number' && Number.isFinite(body.discount_amount) && body.discount_amount > 0) {
    payload.discountMinor = Math.round(body.discount_amount * 100);
    payload.currency = typeof body.currency === 'string' && body.currency ? body.currency : 'RUB';
  }

  if (
    typeof body.discount_percent === 'number' &&
    Number.isFinite(body.discount_percent) &&
    body.discount_percent > 0 &&
    body.discount_percent <= 100
  ) {
    payload.discountPercent = body.discount_percent;
  }

  const msgCandidate =
    (typeof body.error_message === 'string' && body.error_message) ||
    (typeof body.error === 'string' && body.error) ||
    (typeof body.message === 'string' && body.message) ||
    (typeof body.reason === 'string' && body.reason) ||
    (typeof body.description === 'string' && body.description) ||
    undefined;
  if (msgCandidate) {
    payload.message = msgCandidate;
  }

  if (typeof body.conditions_note === 'string' && body.conditions_note.trim()) {
    payload.conditionsNote = body.conditions_note.trim();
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
    if (!PROMO_API_URL_PATTERN.test(url)) {
      return;
    }
    const contentType = response.headers()['content-type'] ?? '';
    if (!contentType.includes('application/json')) {
      return;
    }
    try {
      const json = (await response.json()) as unknown;
      if (json && typeof json === 'object' && !Array.isArray(json)) {
        const extracted = extractStructuredPromoPayload(
          url,
          response.status(),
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
        const attrVal = await loc.getAttribute('data-subtotal-minor');
        if (attrVal) {
          const parsedAttr = Number.parseInt(attrVal, 10);
          if (Number.isFinite(parsedAttr) && parsedAttr >= 0) {
            return parsedAttr;
          }
        }
        const text = (await loc.innerText()).trim();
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
  productCardSelectors: readonly string[];
  addButtonSelectors: readonly string[];
  incrementButtonSelectors: readonly string[];
  subtotalSelectors: readonly string[];
  maxClicks?: number;
}

export async function ensureMinimumBasket(
  options: BasketPreparationOptions,
): Promise<{ addedItems: boolean; subtotalMinor: number }> {
  const { ctx, targetSubtotalMinor } = options;
  const maxClicks = options.maxClicks ?? 12;

  let subtotalMinor = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
  if (subtotalMinor >= targetSubtotalMinor) {
    ctx.trace(`cart already meets target subtotal (${subtotalMinor} >= ${targetSubtotalMinor})`);
    return { addedItems: false, subtotalMinor };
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

  let addedItems = false;
  let clicks = 0;

  // Locate eligible non-excluded product cards and add staple items.
  for (const cardSelector of options.productCardSelectors) {
    const cards = ctx.page.locator(cardSelector);
    const count = await cards.count().catch(() => 0);
    if (count === 0) {
      continue;
    }

    for (let i = 0; i < count && clicks < maxClicks; i += 1) {
      throwIfAborted(ctx.signal);
      const card = cards.nth(i);
      const titleText = (await card.innerText().catch(() => '')).trim();
      const categoryAttr = (await card.getAttribute('data-category').catch(() => '')) ?? '';
      if (isExcludedItemTitle(`${titleText} ${categoryAttr}`)) {
        ctx.trace(`skipping excluded product card #${i}`);
        continue;
      }

      for (const addSel of options.addButtonSelectors) {
        const addBtn = card.locator(addSel).first();
        if (await addBtn.isVisible().catch(() => false)) {
          await addBtn.click({ timeout: 4000 });
          addedItems = true;
          clicks += 1;
          await ctx.page.waitForTimeout(250);
          break;
        }
      }

      subtotalMinor = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
      if (subtotalMinor >= targetSubtotalMinor) {
        break;
      }

      // Try incrementing the added item if an increment (+) button appears.
      while (subtotalMinor < targetSubtotalMinor && clicks < maxClicks) {
        let incremented = false;
        for (const incSel of options.incrementButtonSelectors) {
          const incBtn = card.locator(incSel).first();
          if (await incBtn.isVisible().catch(() => false)) {
            await incBtn.click({ timeout: 4000 });
            addedItems = true;
            clicks += 1;
            incremented = true;
            await ctx.page.waitForTimeout(250);
            break;
          }
        }
        if (!incremented) {
          break;
        }
        const nextSubtotal = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
        if (nextSubtotal <= subtotalMinor) {
          break;
        }
        subtotalMinor = nextSubtotal;
      }

      if (subtotalMinor >= targetSubtotalMinor) {
        break;
      }
    }

    if (addedItems) {
      break;
    }
  }

  // Navigate to cart screen and re-read subtotal.
  await ctx.page.goto(options.cartUrl, { waitUntil: 'domcontentloaded', timeout: 15_000 });
  subtotalMinor = await readCartSubtotalMinor(ctx.page, options.subtotalSelectors);
  ctx.trace(`cart ready after basket prep: subtotal=${subtotalMinor}, addedItems=${addedItems}`);
  return { addedItems, subtotalMinor };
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

  const appliedEl = await findFirstVisible(page, appliedSelectors, 400);
  const errorEl = await findFirstVisible(page, errorSelectors, 400);

  if (appliedEl || apiPayload?.applied === true) {
    const domText = appliedEl ? (await appliedEl.innerText().catch(() => '')).trim() : '';
    const parsedFromDom = parseDiscount(`${domText} ${apiPayload?.message ?? ''}`);
    const discountMinor = apiPayload?.discountMinor ?? parsedFromDom.discountMinor;
    const discountPercent = apiPayload?.discountPercent ?? parsedFromDom.discountPercent;
    const currency =
      apiPayload?.currency ?? (discountMinor !== undefined ? (parsedFromDom.currency ?? 'RUB') : undefined);

    const noteParts: string[] = [];
    if (apiPayload?.conditionsNote) {
      noteParts.push(apiPayload.conditionsNote);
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

  if (errorEl || apiPayload?.applied === false) {
    const domError = errorEl ? (await errorEl.innerText().catch(() => '')).trim() : '';
    const rawMsg = domError || apiPayload?.message || 'Промокод отклонён магазином';
    const classified = classifyRejectReason(rawMsg);
    return {
      outcome: 'rejected',
      sessionHealth: 'ok',
      rejectReason: classified.rejectReason,
      rawReason: classified.rawReason,
    };
  }

  return null;
}

export async function runBoundedCartCleanup(options: {
  page: Page;
  addedItems: boolean;
  removePromoSelectors: readonly string[];
  clearCartSelectors: readonly string[];
  ctx: AdapterContext;
}): Promise<void> {
  const { page, addedItems, removePromoSelectors, clearCartSelectors, ctx } = options;
  if (page.isClosed()) {
    return;
  }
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

  if (addedItems) {
    try {
      const clearBtn = await findFirstVisible(page, clearCartSelectors, 1200);
      if (clearBtn) {
        ctx.trace('cleanup: clearing test basket items');
        await clearBtn.click({ timeout: 3000 });
        await page.waitForTimeout(350);
      }
    } catch (err) {
      ctx.logger.warn('cleanup: failed to clear added basket items', {
        merchant_slug: ctx.merchantSlug,
        error: err,
      });
    }
  }
}
