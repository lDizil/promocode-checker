import type { Page } from 'playwright';
import { runStorefrontPromoCheck, type StorefrontSelectors } from './storefrontHelpers.js';
import type { AdapterContext, AdapterOutcome, MerchantAdapter } from './types.js';

const DEFAULT_LAVKA_BASE_URL = 'https://lavka.yandex.ru';

const LAVKA_AUTH_URL_PATTERN = /(passport\.yandex\.(?:ru|com)|\/auth(?:\/|$|\?)|\/login(?:\/|$|\?))/i;
const LAVKA_LOGIN_WALL_TEXT =
  /(войдите\s+в\s+яндекс|войдите,?\s+чтобы\s+(?:применить|использовать)\s+промокод|авторизуйтесь\s+в\s+аккаунте)/i;

const LAVKA_SELECTORS: StorefrontSelectors = {
  categoryLinks: ['a[href*="/category/"]'],
  productCards: ['[data-testid="product-card"]', 'article[data-product-id]', '.product-card'],
  addButtons: [
    '[data-testid="add-to-cart"]',
    '[data-testid="add-spin-button"]',
    'button:has-text("В корзину")',
    'button[aria-label*="Добавить" i]',
    'button[aria-label*="Увеличить" i]',
  ],
  incrementButtons: [
    '[data-testid="qty-inc"]',
    '[data-testid="add-spin-button"]',
    'button[aria-label*="Увеличить" i]',
    'button:has-text("+")',
  ],
  subtotal: [
    '[data-testid="cart-subtotal"]',
    '[data-cart-subtotal]',
    '.cart-subtotal',
    '[data-testid="mini-cart-button"]',
    '[data-testid="cart-total"]',
  ],
  checkoutEntry: [
    'button:has-text("Перейти к оплате")',
    'a:has-text("Перейти к оплате")',
    'button:has-text("К оформлению")',
  ],
  promoToggle: [
    '[data-testid="promo-toggle"]',
    'button:has-text("Есть промокод")',
    'button:has-text("Ввести промокод")',
    'button:has-text("Промокод")',
  ],
  promoInput: [
    '[data-testid="promocode-field-input"]',
    '[data-testid="promo-input"]',
    'input[name*="promo" i]',
    'input[placeholder*="промокод" i]',
    'input[data-promo-input]',
    '[data-testid*="promo" i] input',
  ],
  promoApply: [
    '[data-testid="promocode-field-button"]:has-text("Применить")',
    '[data-testid="promo-apply"]',
    'button[data-promo-apply]',
    'button:has-text("Применить")',
  ],
  promoApplied: [
    '[data-testid="promo-applied"]',
    '[data-testid="promo-discount"]',
    '.promo-applied',
    'text=/промокод\\s+примен[её]н|скидка\\s+по\\s+промокоду/i',
  ],
  promoError: [
    '[data-testid="promo-error"]',
    '[role="alert"][data-promo-status="error"]',
    '.promo-error',
    'text=/этот\\s+промокод\\s+(?:не|только|уже|ист[её]к)|промокод\\s+(?:не\\s+найден|ист[её]к|не\\s+действует|уже\\s+использован|недоступен|только\\s+для)/i',
  ],
  promoRemove: [
    '[data-testid="promocode-field-button"]:has-text("Сбросить")',
    '[data-testid="promo-remove"]',
    'button[data-promo-remove]',
    'button[aria-label*="Удалить промокод" i]',
    'button:has-text("Удалить промокод")',
    'button:has-text("Сбросить промокод")',
    'button:has-text("Сбросить")',
  ],
  cartClear: [
    '[data-testid="cart-clear"]',
    '[data-testid="clear-cart-button"]',
    'button[aria-label*="Очистить корзину" i]',
    'button:has-text("Очистить корзину")',
  ],
};

const LAVKA_AUTH_OR_CAPTCHA_MODAL_PATTERN =
  /(войдите|войти|авториз|парол|смс|капч|captcha|не\s+робот|телефон|оплат|карт)/i;

async function dismissLavkaPopups(page: Page): Promise<void> {
  try {
    const dialogs = page.locator(
      '[data-testid="install-app-modal"], [data-testid="demo-catalog-popup"], [role="dialog"][aria-modal="true"], [data-testid="modal"][aria-hidden="false"]',
    );
    const count = await dialogs.count().catch(() => 0);
    for (let i = 0; i < Math.min(count, 8); i += 1) {
      const dialog = dialogs.nth(i);
      if (!(await dialog.isVisible().catch(() => false))) {
        continue;
      }
      // Never auto-dismiss modals that host iframes (e.g. SmartCaptcha, Passport, 3DS) or login/captcha markers.
      const hasProtectedChild =
        (await dialog
          .locator('iframe, [data-testid*="captcha" i], [data-testid="login-wall"], form[action*="passport"]')
          .count()
          .catch(() => 1)) > 0;
      if (hasProtectedChild) {
        continue;
      }
      const text = (await dialog.innerText({ timeout: 500 }).catch(() => '')).trim();
      if (!text || LAVKA_AUTH_OR_CAPTCHA_MODAL_PATTERN.test(text)) {
        continue;
      }
      const dismissBtn = dialog
        .locator(
          'button:has-text("Понятно"), button:has-text("Хорошо"), button[aria-label*="Закрыть" i], button[data-testid*="close" i]',
        )
        .first();
      if (await dismissBtn.isVisible().catch(() => false)) {
        await dismissBtn.click({ timeout: 2000 }).catch(() => {});
        await page.waitForTimeout(300);
      } else {
        await page.keyboard.press('Escape').catch(() => {});
        await page.waitForTimeout(300);
      }
    }
  } catch {
    // Non-fatal popup dismissal.
  }
}

async function detectLavkaNeedsReauth(page: Page): Promise<boolean> {
  if (LAVKA_AUTH_URL_PATTERN.test(page.url())) {
    return true;
  }
  try {
    return await page.evaluate((patternSource) => {
      const hasProfile = Boolean(
        document.querySelector('[data-testid="user-profile"], [data-testid="profile-button"], [data-user-authenticated="true"]'),
      );
      if (hasProfile) {
        return false;
      }
      const loginWall = document.querySelector(
        '[data-testid="login-wall"], [data-auth-required="true"], form[action*="passport.yandex"], [data-testid="sign-in"]',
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
      dismissPopups: dismissLavkaPopups,
    });
  }
}
