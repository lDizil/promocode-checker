import type { Page } from 'playwright';
import {
  DEFAULT_TARGET_SUBTOTAL_MINOR,
  detectPageBlockingState,
  getServicePipeChallengeState,
  throwIfAborted,
  waitWithSignal,
} from './detection.js';
import {
  attachPromoResponseObserver,
  ensureMinimumBasket,
  findFirstVisible,
  interpretPromoResult,
  runBoundedCartCleanup,
} from './storefrontHelpers.js';
import type { AdapterContext, AdapterOutcome, MerchantAdapter } from './types.js';

const DEFAULT_KUPER_BASE_URL = 'https://kuper.ru';
const DEFAULT_CHALLENGE_WAIT_MS = 5000;

const KUPER_AUTH_URL_PATTERN = /(id\.sber\.ru|\/login(?:\/|$|\?)|\/auth(?:\/|$|\?)|\/signin(?:\/|$|\?))/i;
const KUPER_LOGIN_WALL_TEXT =
  /(войдите,?\s+чтобы\s+(?:применить|ввести)\s+промокод|войти\s+по\s+сбер\s*id|войдите\s+по\s+номеру\s+телефона|требуется\s+авторизация)/i;

const KUPER_SELECTORS = {
  productCards: ['[data-testid="product-card"]', '[data-qa="product-card"]', '.product-card'],
  addButtons: [
    '[data-testid="add-to-cart"]',
    'button:has-text("В корзину")',
    'button[aria-label*="Добавить" i]',
  ],
  incrementButtons: [
    '[data-testid="qty-inc"]',
    'button[aria-label*="Увеличить" i]',
    'button:has-text("+")',
  ],
  subtotal: ['[data-testid="cart-subtotal"]', '[data-qa="cart-subtotal"]', '.cart-subtotal'],
  promoToggle: [
    '[data-testid="promo-toggle"]',
    'button:has-text("Есть промокод")',
    'button:has-text("Промокод")',
  ],
  promoInput: [
    '[data-testid="promo-input"]',
    'input[name*="promo" i]',
    'input[placeholder*="промокод" i]',
    'input[data-promo-input]',
  ],
  promoApply: [
    '[data-testid="promo-apply"]',
    'button[data-promo-apply]',
    'button:has-text("Применить")',
  ],
  promoApplied: ['[data-testid="promo-applied"]', '[data-testid="promo-discount"]', '.promo-applied'],
  promoError: ['[data-testid="promo-error"]', '[role="alert"][data-promo-status="error"]', '.promo-error'],
  promoRemove: [
    '[data-testid="promo-remove"]',
    'button[data-promo-remove]',
    'button[aria-label*="Удалить промокод" i]',
    'button:has-text("Удалить промокод")',
    'button:has-text("Убрать")',
  ],
  cartClear: [
    '[data-testid="cart-clear"]',
    'button[aria-label*="Очистить корзину" i]',
    'button:has-text("Очистить корзину")',
  ],
} as const;

async function waitForServicePipeChallengeResolution(
  page: Page,
  maxWaitMs: number,
  signal: AbortSignal,
): Promise<boolean> {
  let state = await getServicePipeChallengeState(page);
  if (state === 'clear') {
    return true;
  }
  const deadline = Date.now() + maxWaitMs;
  while (Date.now() < deadline) {
    throwIfAborted(signal);
    await waitWithSignal(Math.min(150, Math.max(50, deadline - Date.now())), signal);
    state = await getServicePipeChallengeState(page);
    if (state === 'clear') {
      await page.waitForLoadState('domcontentloaded', { timeout: 3000 }).catch(() => {});
      // Re-verify once settled so we do not mistake a transient pre-redirect DOM for cleared state.
      if ((await getServicePipeChallengeState(page)) === 'clear') {
        return true;
      }
    }
  }
  return (await getServicePipeChallengeState(page)) === 'clear';
}

async function detectKuperNeedsReauth(page: Page): Promise<boolean> {
  if (KUPER_AUTH_URL_PATTERN.test(page.url())) {
    return true;
  }
  try {
    return await page.evaluate((patternSource) => {
      const hasProfile = Boolean(
        document.querySelector('[data-testid="user-profile"], [data-user-authenticated="true"]'),
      );
      if (hasProfile) {
        return false;
      }
      const loginPrompt = document.querySelector(
        '[data-testid="login-wall"], [data-testid="login-button"], [data-auth-required="true"]',
      );
      if (loginPrompt) {
        return true;
      }
      const text = (document.body?.innerText ?? '').slice(0, 3000);
      return new RegExp(patternSource, 'i').test(text);
    }, KUPER_LOGIN_WALL_TEXT.source);
  } catch {
    return false;
  }
}

export class KuperAdapter implements MerchantAdapter {
  readonly merchantSlug = 'kuper';
  readonly supportedPlatforms = ['web', 'mobile_web'] as const;

  async checkPromo(ctx: AdapterContext): Promise<AdapterOutcome> {
    const baseUrl = (ctx.override?.baseUrl ?? DEFAULT_KUPER_BASE_URL).replace(/\/$/, '');
    const cartUrl = `${baseUrl}/cart`;
    const challengeWaitMs = ctx.override?.challengeWaitMs ?? DEFAULT_CHALLENGE_WAIT_MS;
    const targetSubtotal = ctx.basketHint.minOrderMinor ?? DEFAULT_TARGET_SUBTOTAL_MINOR;
    const observer = attachPromoResponseObserver(ctx.page);

    let addedItems = false;

    try {
      throwIfAborted(ctx.signal);
      ctx.trace(`opening Kuper storefront (${ctx.platform})`);
      const homeResp = await ctx.page.goto(`${baseUrl}/`, {
        waitUntil: 'domcontentloaded',
        timeout: 15_000,
      });

      // Allow legitimate browser JS challenge (/exhkqyad) a brief window to resolve naturally.
      const challengeResolved = await waitForServicePipeChallengeResolution(
        ctx.page,
        challengeWaitMs,
        ctx.signal,
      );
      if (!challengeResolved) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'captcha',
          sessionHealth: 'captcha',
          rawReason: 'ServicePipe JS challenge (/exhkqyad) did not resolve automatically',
        };
      }

      const blockedHome = await detectPageBlockingState(ctx.page, homeResp?.status());
      if (blockedHome) {
        return blockedHome;
      }
      if (await detectKuperNeedsReauth(ctx.page)) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'needs_reauth',
          sessionHealth: 'needs_reauth',
          rawReason: 'Kuper authentication (phone / Sber ID) required',
        };
      }

      throwIfAborted(ctx.signal);
      const cartResp = await ctx.page.goto(cartUrl, {
        waitUntil: 'domcontentloaded',
        timeout: 15_000,
      });

      const cartChallengeResolved = await waitForServicePipeChallengeResolution(
        ctx.page,
        challengeWaitMs,
        ctx.signal,
      );
      if (!cartChallengeResolved) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'captcha',
          sessionHealth: 'captcha',
          rawReason: 'ServicePipe JS challenge (/exhkqyad) blocked cart navigation',
        };
      }

      const blockedCart = await detectPageBlockingState(ctx.page, cartResp?.status());
      if (blockedCart) {
        return blockedCart;
      }
      if (await detectKuperNeedsReauth(ctx.page)) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'needs_reauth',
          sessionHealth: 'needs_reauth',
          rawReason: 'Kuper login prompt displayed on cart screen',
        };
      }

      const basket = await ensureMinimumBasket({
        ctx,
        catalogUrl: `${baseUrl}/`,
        cartUrl,
        targetSubtotalMinor: targetSubtotal,
        productCardSelectors: KUPER_SELECTORS.productCards,
        addButtonSelectors: KUPER_SELECTORS.addButtons,
        incrementButtonSelectors: KUPER_SELECTORS.incrementButtons,
        subtotalSelectors: KUPER_SELECTORS.subtotal,
      });
      addedItems = basket.addedItems;

      const blockedAfterBasket = await detectPageBlockingState(ctx.page);
      if (blockedAfterBasket) {
        return blockedAfterBasket;
      }
      if (await detectKuperNeedsReauth(ctx.page)) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'needs_reauth',
          sessionHealth: 'needs_reauth',
          rawReason: 'Kuper session unauthenticated before promo input',
        };
      }

      let promoInput = await findFirstVisible(ctx.page, KUPER_SELECTORS.promoInput, 1200);
      if (!promoInput) {
        const toggle = await findFirstVisible(ctx.page, KUPER_SELECTORS.promoToggle, 1200);
        if (toggle) {
          await toggle.click({ timeout: 3000 });
          promoInput = await findFirstVisible(ctx.page, KUPER_SELECTORS.promoInput, 2000);
        }
      }

      if (!promoInput) {
        if (await detectKuperNeedsReauth(ctx.page)) {
          return {
            outcome: 'inconclusive',
            inconclusiveReason: 'needs_reauth',
            sessionHealth: 'needs_reauth',
            rawReason: 'Kuper requires login to reveal promo code field',
          };
        }
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'internal_error',
          sessionHealth: 'ok',
          rawReason: 'Promo code input not found on Kuper cart page',
        };
      }

      const applyBtn = await findFirstVisible(ctx.page, KUPER_SELECTORS.promoApply, 2000);
      if (!applyBtn) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'internal_error',
          sessionHealth: 'ok',
          rawReason: 'Promo code apply button not found on Kuper cart page',
        };
      }

      throwIfAborted(ctx.signal);
      observer.reset();
      ctx.trace('entering promo code on Kuper cart (strictly before checkout/payment)');
      await promoInput.fill(ctx.code);
      await applyBtn.click({ timeout: 4000 });

      const waitDeadline = Date.now() + 6000;
      while (Date.now() < waitDeadline) {
        throwIfAborted(ctx.signal);

        const blocking = await detectPageBlockingState(ctx.page);
        if (blocking) {
          return blocking;
        }
        if (await detectKuperNeedsReauth(ctx.page)) {
          return {
            outcome: 'inconclusive',
            inconclusiveReason: 'needs_reauth',
            sessionHealth: 'needs_reauth',
            rawReason: 'Kuper requested authentication during promo apply',
          };
        }

        const interpreted = await interpretPromoResult(
          ctx.page,
          observer,
          KUPER_SELECTORS.promoApplied,
          KUPER_SELECTORS.promoError,
          basket.subtotalMinor,
        );
        if (interpreted) {
          return interpreted;
        }

        await ctx.page.waitForTimeout(200);
      }

      return {
        outcome: 'inconclusive',
        inconclusiveReason: 'timeout',
        sessionHealth: 'ok',
        rawReason: 'Timed out waiting for Kuper promo application response',
      };
    } finally {
      observer.detach();
      // Mandatory ADR-09 §2.2 cleanup: always clear applied promo and any added test items.
      await runBoundedCartCleanup({
        page: ctx.page,
        addedItems,
        removePromoSelectors: KUPER_SELECTORS.promoRemove,
        clearCartSelectors: KUPER_SELECTORS.cartClear,
        ctx,
      });
    }
  }
}
