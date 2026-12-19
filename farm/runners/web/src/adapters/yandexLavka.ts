import type { Page } from 'playwright';
import {
  DEFAULT_TARGET_SUBTOTAL_MINOR,
  detectPageBlockingState,
  throwIfAborted,
} from './detection.js';
import {
  attachPromoResponseObserver,
  ensureMinimumBasket,
  findFirstVisible,
  interpretPromoResult,
  runBoundedCartCleanup,
} from './storefrontHelpers.js';
import type { AdapterContext, AdapterOutcome, MerchantAdapter } from './types.js';

const DEFAULT_LAVKA_BASE_URL = 'https://lavka.yandex.ru';

const LAVKA_AUTH_URL_PATTERN = /(passport\.yandex\.(?:ru|com)|\/auth(?:\/|$|\?)|\/login(?:\/|$|\?))/i;
const LAVKA_LOGIN_WALL_TEXT =
  /(войдите\s+в\s+яндекс|войдите,?\s+чтобы\s+(?:применить|использовать)\s+промокод|авторизуйтесь\s+в\s+аккаунте)/i;

const LAVKA_SELECTORS = {
  productCards: ['[data-testid="product-card"]', 'article[data-product-id]', '.product-card'],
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
  subtotal: ['[data-testid="cart-subtotal"]', '[data-cart-subtotal]', '.cart-subtotal'],
  promoToggle: [
    '[data-testid="promo-toggle"]',
    'button:has-text("Есть промокод")',
    'button:has-text("Ввести промокод")',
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
    'button:has-text("Сбросить промокод")',
  ],
  cartClear: [
    '[data-testid="cart-clear"]',
    'button[aria-label*="Очистить корзину" i]',
    'button:has-text("Очистить корзину")',
  ],
} as const;

async function detectLavkaNeedsReauth(page: Page): Promise<boolean> {
  if (LAVKA_AUTH_URL_PATTERN.test(page.url())) {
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
      const loginWall = document.querySelector(
        '[data-testid="login-wall"], [data-auth-required="true"], form[action*="passport.yandex"]',
      );
      if (loginWall) {
        return true;
      }
      const text = (document.body?.innerText ?? '').slice(0, 3000);
      return new RegExp(patternSource, 'i').test(text);
    }, LAVKA_LOGIN_WALL_TEXT.source);
  } catch {
    return false;
  }
}

export class YandexLavkaAdapter implements MerchantAdapter {
  readonly merchantSlug = 'yandex-lavka';
  readonly supportedPlatforms = ['web', 'mobile_web'] as const;

  async checkPromo(ctx: AdapterContext): Promise<AdapterOutcome> {
    const baseUrl = (ctx.override?.baseUrl ?? DEFAULT_LAVKA_BASE_URL).replace(/\/$/, '');
    const cartUrl = `${baseUrl}/cart`;
    const targetSubtotal = ctx.basketHint.minOrderMinor ?? DEFAULT_TARGET_SUBTOTAL_MINOR;
    const observer = attachPromoResponseObserver(ctx.page);

    let addedItems = false;

    try {
      throwIfAborted(ctx.signal);
      ctx.trace(`opening Yandex Lavka storefront (${ctx.platform})`);
      const homeResp = await ctx.page.goto(`${baseUrl}/`, {
        waitUntil: 'domcontentloaded',
        timeout: 15_000,
      });

      const blockedHome = await detectPageBlockingState(ctx.page, homeResp?.status());
      if (blockedHome) {
        return blockedHome;
      }
      if (await detectLavkaNeedsReauth(ctx.page)) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'needs_reauth',
          sessionHealth: 'needs_reauth',
          rawReason: 'Yandex ID login required on Yandex Lavka',
        };
      }

      // Open cart first to inspect whether a reusable baseline basket already exists.
      throwIfAborted(ctx.signal);
      const cartResp = await ctx.page.goto(cartUrl, {
        waitUntil: 'domcontentloaded',
        timeout: 15_000,
      });
      const blockedCart = await detectPageBlockingState(ctx.page, cartResp?.status());
      if (blockedCart) {
        return blockedCart;
      }
      if (await detectLavkaNeedsReauth(ctx.page)) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'needs_reauth',
          sessionHealth: 'needs_reauth',
          rawReason: 'Yandex ID login wall detected on cart screen',
        };
      }

      const basket = await ensureMinimumBasket({
        ctx,
        catalogUrl: `${baseUrl}/`,
        cartUrl,
        targetSubtotalMinor: targetSubtotal,
        productCardSelectors: LAVKA_SELECTORS.productCards,
        addButtonSelectors: LAVKA_SELECTORS.addButtons,
        incrementButtonSelectors: LAVKA_SELECTORS.incrementButtons,
        subtotalSelectors: LAVKA_SELECTORS.subtotal,
      });
      addedItems = basket.addedItems;

      const blockedAfterBasket = await detectPageBlockingState(ctx.page);
      if (blockedAfterBasket) {
        return blockedAfterBasket;
      }
      if (await detectLavkaNeedsReauth(ctx.page)) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'needs_reauth',
          sessionHealth: 'needs_reauth',
          rawReason: 'Session logged out before promo code entry',
        };
      }

      // Expand promo section if collapsed.
      let promoInput = await findFirstVisible(ctx.page, LAVKA_SELECTORS.promoInput, 1200);
      if (!promoInput) {
        const toggle = await findFirstVisible(ctx.page, LAVKA_SELECTORS.promoToggle, 1200);
        if (toggle) {
          await toggle.click({ timeout: 3000 });
          promoInput = await findFirstVisible(ctx.page, LAVKA_SELECTORS.promoInput, 2000);
        }
      }

      if (!promoInput) {
        if (await detectLavkaNeedsReauth(ctx.page)) {
          return {
            outcome: 'inconclusive',
            inconclusiveReason: 'needs_reauth',
            sessionHealth: 'needs_reauth',
            rawReason: 'Promo code input requires Yandex ID login',
          };
        }
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'internal_error',
          sessionHealth: 'ok',
          rawReason: 'Promo code input not found on Yandex Lavka cart page',
        };
      }

      const applyBtn = await findFirstVisible(ctx.page, LAVKA_SELECTORS.promoApply, 2000);
      if (!applyBtn) {
        return {
          outcome: 'inconclusive',
          inconclusiveReason: 'internal_error',
          sessionHealth: 'ok',
          rawReason: 'Promo code apply button not found on Yandex Lavka cart page',
        };
      }

      throwIfAborted(ctx.signal);
      observer.reset();
      ctx.trace('entering promo code on Yandex Lavka cart (strictly before checkout)');
      await promoInput.fill(ctx.code);
      await applyBtn.click({ timeout: 4000 });

      // Wait up to 6s for either promo API payload, DOM outcome, or blocking challenge.
      const waitDeadline = Date.now() + 6000;
      while (Date.now() < waitDeadline) {
        throwIfAborted(ctx.signal);

        const blocking = await detectPageBlockingState(ctx.page);
        if (blocking) {
          return blocking;
        }
        if (await detectLavkaNeedsReauth(ctx.page)) {
          return {
            outcome: 'inconclusive',
            inconclusiveReason: 'needs_reauth',
            sessionHealth: 'needs_reauth',
            rawReason: 'Yandex ID login required to apply promo code',
          };
        }

        const interpreted = await interpretPromoResult(
          ctx.page,
          observer,
          LAVKA_SELECTORS.promoApplied,
          LAVKA_SELECTORS.promoError,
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
        rawReason: 'Timed out waiting for Yandex Lavka promo application response',
      };
    } finally {
      observer.detach();
      // Mandatory ADR-09 §2.2 cleanup: always clear applied promo and any added test items.
      await runBoundedCartCleanup({
        page: ctx.page,
        addedItems,
        removePromoSelectors: LAVKA_SELECTORS.promoRemove,
        clearCartSelectors: LAVKA_SELECTORS.cartClear,
        ctx,
      });
    }
  }
}
