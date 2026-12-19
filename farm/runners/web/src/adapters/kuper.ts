import type { Page } from 'playwright';
import {
  getServicePipeChallengeState,
  throwIfAborted,
  waitWithSignal,
} from './detection.js';
import { runStorefrontPromoCheck, type StorefrontSelectors } from './storefrontHelpers.js';
import type { AdapterContext, AdapterOutcome, MerchantAdapter } from './types.js';

const DEFAULT_KUPER_BASE_URL = 'https://kuper.ru';
const DEFAULT_CHALLENGE_WAIT_MS = 5000;

const KUPER_AUTH_URL_PATTERN = /(id\.sber\.ru|\/login(?:\/|$|\?)|\/auth(?:\/|$|\?)|\/signin(?:\/|$|\?))/i;
const KUPER_LOGIN_WALL_TEXT =
  /(войдите,?\s+чтобы\s+(?:применить|ввести)\s+промокод|войти\s+по\s+сбер\s*id|войдите\s+по\s+номеру\s+телефона|требуется\s+авторизация)/i;

const KUPER_SELECTORS: StorefrontSelectors = {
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
  retailerLinks: ['[data-testid="retailer-link"]', '[data-retailer]', '.retailer-link'],
};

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
    const challengeWaitMs = ctx.override?.challengeWaitMs ?? DEFAULT_CHALLENGE_WAIT_MS;
    return runStorefrontPromoCheck(ctx, {
      merchantLabel: 'Kuper',
      baseUrl: ctx.override?.baseUrl ?? DEFAULT_KUPER_BASE_URL,
      selectors: KUPER_SELECTORS,
      detectNeedsReauth: detectKuperNeedsReauth,
      async afterNavigate(innerCtx, stage) {
        const resolved = await waitForServicePipeChallengeResolution(
          innerCtx.page,
          challengeWaitMs,
          innerCtx.signal,
        );
        if (!resolved) {
          return {
            outcome: 'inconclusive',
            inconclusiveReason: 'captcha',
            sessionHealth: 'captcha',
            rawReason:
              stage === 'cart'
                ? 'ServicePipe JS challenge (/exhkqyad) blocked cart navigation'
                : 'ServicePipe JS challenge (/exhkqyad) did not resolve automatically',
          };
        }
        return null;
      },
    });
  }
}
