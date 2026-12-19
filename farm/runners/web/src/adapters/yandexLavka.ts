import type { Page } from 'playwright';
import { runStorefrontPromoCheck, type StorefrontSelectors } from './storefrontHelpers.js';
import type { AdapterContext, AdapterOutcome, MerchantAdapter } from './types.js';

const DEFAULT_LAVKA_BASE_URL = 'https://lavka.yandex.ru';

const LAVKA_AUTH_URL_PATTERN = /(passport\.yandex\.(?:ru|com)|\/auth(?:\/|$|\?)|\/login(?:\/|$|\?))/i;
const LAVKA_LOGIN_WALL_TEXT =
  /(войдите\s+в\s+яндекс|войдите,?\s+чтобы\s+(?:применить|использовать)\s+промокод|авторизуйтесь\s+в\s+аккаунте)/i;

const LAVKA_SELECTORS: StorefrontSelectors = {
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
};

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
    return runStorefrontPromoCheck(ctx, {
      merchantLabel: 'Yandex Lavka',
      baseUrl: ctx.override?.baseUrl ?? DEFAULT_LAVKA_BASE_URL,
      selectors: LAVKA_SELECTORS,
      detectNeedsReauth: detectLavkaNeedsReauth,
    });
  }
}
