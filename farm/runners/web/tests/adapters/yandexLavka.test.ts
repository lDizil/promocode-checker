import { afterAll, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { type Browser, chromium } from 'playwright';
import { AdapterRegistry, createDefaultAdapterRegistry } from '../../src/adapters/registry.js';
import type { MerchantAdapter } from '../../src/adapters/types.js';
import {
  runStorefrontPromoCheck,
} from '../../src/adapters/storefrontHelpers.js';
import { PlaywrightJobExecutor } from '../../src/browser/executor.js';
import { createSessionBrowserContext, parseStorageState } from '../../src/browser/sessionContext.js';
import { REQUIRED_CHROME_ARG } from '../../src/config.js';
import { Logger } from '../../src/logger.js';
import type { FarmJobLease, WebPlatform } from '../../src/types.js';
import {
  type LavkaFixtureServer,
  startYandexLavkaFixtureServer,
} from '../fixtures/yandexLavkaServer.js';

function makeAuthState(cookieValue = 'valid', extraSecret = 'top_secret_cookie_value_998877'): string {
  return JSON.stringify({
    cookies: [
      {
        name: 'lavka_session',
        value: cookieValue,
        domain: '127.0.0.1',
        path: '/',
        expires: -1,
        httpOnly: true,
        secure: false,
        sameSite: 'Lax',
      },
      {
        name: 'Session_id',
        value: extraSecret,
        domain: '127.0.0.1',
        path: '/',
        expires: -1,
        httpOnly: true,
        secure: false,
        sameSite: 'Lax',
      },
    ],
    origins: [],
  });
}

function makeLavkaJob(overrides: Partial<FarmJobLease> = {}): FarmJobLease {
  return {
    job_id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
    merchant_slug: 'yandex-lavka',
    code: 'SAVE300',
    platform: 'web',
    customer_type: 'existing',
    region: 'RU-MOW',
    basket_hint_json: JSON.stringify({ min_order_minor: 30_000 }),
    timeout_sec: 30,
    session_id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
    auth_state_json: makeAuthState(),
    proxy_url: '',
    device_external_id: 'web-1',
    lease_expires_unix_ms: Date.now() + 45_000,
    ...overrides,
  };
}

describe('YandexLavkaAdapter (real Playwright)', () => {
  let browser: Browser;
  let fixture: LavkaFixtureServer;
  let executor: PlaywrightJobExecutor;

  beforeAll(async () => {
    fixture = await startYandexLavkaFixtureServer();
    browser = await chromium.launch({ headless: true, args: [REQUIRED_CHROME_ARG] });
    executor = new PlaywrightJobExecutor({
      browser,
      registry: createDefaultAdapterRegistry(),
      logger: new Logger({ level: 'error', sink: () => {} }),
      adapterOverrides: {
        'yandex-lavka': { baseUrl: fixture.url },
      },
    });
  });

  beforeEach(() => {
    fixture.reset();
  });

  afterAll(async () => {
    await browser.close();
    await fixture.close();
  });

  it('applies fixed RUB discount, skips §1.8 excluded items, and runs finally cleanup', async () => {
    const result = await executor.execute(makeLavkaJob({ code: 'SAVE300' }), new AbortController().signal);

    expect(result.outcome).toBe('applied');
    expect(result.discount_minor).toBe(30_000);
    expect(result.currency).toBe('RUB');
    expect(result.session_health).toBe('ok');

    // Excluded §1.8 products (alcohol, gift certificate, pharmacy) must never be added.
    expect(fixture.state.addedProductIds.length).toBeGreaterThan(0);
    expect(fixture.state.addedProductIds).not.toContain('alc-wine');
    expect(fixture.state.addedProductIds).not.toContain('gift-cert');
    expect(fixture.state.addedProductIds).not.toContain('pharmacy-vit');
    expect(fixture.state.addedProductIds).toContain('milk-1l');

    // Mandatory ADR-09 §2.2 cleanup verified on fixture server.
    expect(fixture.state.promoRemoveCount).toBe(1);
    expect(fixture.state.cartClearCount).toBe(1);
    expect(fixture.state.paymentEndpointHits).toBe(0);
  });

  it('applies percentage discount and preserves existing basket without clearing it', async () => {
    fixture.reset({ preloadedSubtotalMinor: 60_000 });
    const result = await executor.execute(makeLavkaJob({ code: 'PCT15' }), new AbortController().signal);

    expect(result.outcome).toBe('applied');
    expect(result.discount_percent).toBe(15);
    expect(result.session_health).toBe('ok');
    expect(fixture.state.addedProductIds).toHaveLength(0);
    expect(fixture.state.promoRemoveCount).toBe(1);
    expect(fixture.state.cartClearCount).toBe(0);
  });

  it.each([
    ['UNKNOWN99', 'expired'],
    ['MIN1500', 'min_order'],
    ['FIRSTONLY', 'new_customers'],
    ['EXCLUDEDPROD', 'products'],
  ] as const)('classifies rejected code %s as %s', async (code, expectedReason) => {
    fixture.reset({ preloadedSubtotalMinor: 50_000 });
    const result = await executor.execute(makeLavkaJob({ code }), new AbortController().signal);

    expect(result.outcome).toBe('rejected');
    expect(result.reject_reason).toBe(expectedReason);
    expect(result.raw_reason).toBeTruthy();
    expect(result.session_health).toBe('ok');
    expect(fixture.state.paymentEndpointHits).toBe(0);
  });

  it('detects SmartCaptcha, returns inconclusive/captcha with PNG screenshot and redacted logs', async () => {
    fixture.reset({ mode: 'smartcaptcha' });
    const result = await executor.execute(makeLavkaJob(), new AbortController().signal);

    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('captcha');
    expect(result.session_health).toBe('captcha');
    expect(result.artifacts).toBeDefined();

    const screenshot = result.artifacts?.find((a) => a.kind === 'screenshot');
    expect(screenshot).toBeDefined();
    expect(screenshot?.content_type).toBe('image/png');
    expect(screenshot?.data.subarray(0, 4).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47]))).toBe(true);

    const logArtifact = result.artifacts?.find((a) => a.kind === 'log');
    expect(logArtifact).toBeDefined();
    expect(logArtifact?.data.toString('utf8')).not.toContain('top_secret_cookie_value_998877');
  });

  it('detects login redirect as needs_reauth', async () => {
    fixture.reset({ mode: 'needs_reauth' });
    const result = await executor.execute(
      makeLavkaJob({ auth_state_json: makeAuthState('expired') }),
      new AbortController().signal,
    );

    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('needs_reauth');
    expect(result.session_health).toBe('needs_reauth');
  });

  it('detects HTTP 503 as shop_unavailable', async () => {
    fixture.reset({ mode: 'shop_unavailable' });
    const result = await executor.execute(makeLavkaJob(), new AbortController().signal);

    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('shop_unavailable');
    expect(result.session_health).toBe('ok');
  });

  it('handles malformed auth_state_json and invalid cookie objects safely as needs_reauth without crashing', async () => {
    const invalidCases = [
      'not-valid-json',
      JSON.stringify({ cookies: [{ name: 'lavka_session', value: 'valid' }] }), // missing domain/url
      JSON.stringify({ cookies: ['bad-cookie-entry'] }),
      JSON.stringify({ cookies: [], origins: [{ origin: 'not-a-url', localStorage: [] }] }),
    ];

    for (const badState of invalidCases) {
      const result = await executor.execute(
        makeLavkaJob({ auth_state_json: badState }),
        new AbortController().signal,
      );
      expect(result.outcome).toBe('inconclusive');
      expect(result.inconclusive_reason).toBe('needs_reauth');
      expect(result.session_health).toBe('needs_reauth');
    }
  });

  it('maps empty-body promo XHR 503 to shop_unavailable and 401 to needs_reauth', async () => {
    fixture.reset({ mode: 'promo_empty_503', preloadedSubtotalMinor: 50_000 });
    const res503 = await executor.execute(makeLavkaJob({ code: 'SAVE300' }), new AbortController().signal);
    expect(res503.outcome).toBe('inconclusive');
    expect(res503.inconclusive_reason).toBe('shop_unavailable');
    expect(res503.session_health).toBe('ok');

    fixture.reset({ mode: 'promo_empty_401', preloadedSubtotalMinor: 50_000 });
    const res401 = await executor.execute(makeLavkaJob({ code: 'SAVE300' }), new AbortController().signal);
    expect(res401.outcome).toBe('inconclusive');
    expect(res401.inconclusive_reason).toBe('needs_reauth');
    expect(res401.session_health).toBe('needs_reauth');
  });

  it('captures pre-cleanup diagnostic screenshot and clears cart when SmartCaptcha triggers after basket prep', async () => {
    fixture.reset({ mode: 'smartcaptcha_on_promo' });
    const result = await executor.execute(makeLavkaJob({ code: 'SAVE300' }), new AbortController().signal);

    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('captcha');
    expect(result.session_health).toBe('captcha');
    expect(fixture.state.addedProductIds.length).toBeGreaterThan(0);
    expect(fixture.state.cartClearCount).toBe(1);

    const screenshot = result.artifacts?.find((a) => a.kind === 'screenshot');
    expect(screenshot).toBeDefined();
    expect(JSON.parse(screenshot!.meta_json)).toMatchObject({ captured_before_cleanup: true });
  });

  it('triggers finally cart cleanup via runStorefrontPromoCheck even when ensureMinimumBasket throws mid-flow', async () => {
    const adapterWithMidFlowFault: MerchantAdapter = {
      merchantSlug: 'yandex-lavka',
      supportedPlatforms: ['web'],
      async checkPromo(ctx) {
        let cartVisits = 0;
        await ctx.page.route('**/cart', async (route) => {
          cartVisits += 1;
          // Visit 1: initial cart check (empty). Visit 2: post-add navigation inside ensureMinimumBasket -> fail!
          // Visit 3: finally runBoundedCartCleanup navigation -> succeed so cart clears!
          if (cartVisits === 2) {
            await route.abort('failed');
            return;
          }
          await route.continue();
        });
        return runStorefrontPromoCheck(ctx, {
          merchantLabel: 'Yandex Lavka',
          baseUrl: fixture.url,
          selectors: {
            productCards: ['[data-testid="product-card"]'],
            addButtons: ['[data-testid="add-to-cart"]'],
            incrementButtons: ['[data-testid="qty-inc"]'],
            subtotal: ['[data-testid="cart-subtotal"]'],
            promoToggle: ['[data-testid="promo-toggle"]'],
            promoInput: ['[data-testid="promo-input"]'],
            promoApply: ['[data-testid="promo-apply"]'],
            promoApplied: ['[data-testid="promo-applied"]'],
            promoError: ['[data-testid="promo-error"]'],
            promoRemove: ['[data-testid="promo-remove"]'],
            cartClear: ['[data-testid="cart-clear"]'],
          },
          detectNeedsReauth: async () => false,
        });
      },
    };

    const customExec = new PlaywrightJobExecutor({
      browser,
      registry: new AdapterRegistry().register(adapterWithMidFlowFault),
      logger: new Logger({ level: 'error', sink: () => {} }),
    });

    const result = await customExec.execute(makeLavkaJob(), new AbortController().signal);
    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('internal_error');
    expect(fixture.state.addedProductIds).toContain('milk-1l');
    expect(fixture.state.cartClearCount).toBe(1);
    const screenshot = result.artifacts?.find((a) => a.kind === 'screenshot');
    expect(screenshot).toBeDefined();
    expect(JSON.parse(screenshot!.meta_json)).toMatchObject({ captured_before_cleanup: true });
  });

  it('redacts localStorage secrets from both raw_reason and log artifact when adapter throws', async () => {
    const lsSecret = 'ls_bearer_secret_987654321';
    const stateWithLocalStorage = JSON.stringify({
      cookies: [
        {
          name: 'lavka_session',
          value: 'valid',
          domain: '127.0.0.1',
          path: '/',
          expires: -1,
          httpOnly: true,
          secure: false,
          sameSite: 'Lax',
        },
      ],
      origins: [
        {
          origin: fixture.url,
          localStorage: [{ name: 'auth_token', value: lsSecret }],
        },
      ],
    });

    const leakyAdapter: MerchantAdapter = {
      merchantSlug: 'yandex-lavka',
      supportedPlatforms: ['web'],
      async checkPromo(ctx) {
        ctx.trace(`saw localStorage token ${lsSecret}`);
        throw new Error(`upstream failed with token ${lsSecret} and Cookie: a=1; b=${lsSecret}`);
      },
    };

    const customExec = new PlaywrightJobExecutor({
      browser,
      registry: new AdapterRegistry().register(leakyAdapter),
      logger: new Logger({ level: 'error', sink: () => {} }),
    });

    const result = await customExec.execute(
      makeLavkaJob({ auth_state_json: stateWithLocalStorage }),
      new AbortController().signal,
    );

    expect(result.outcome).toBe('inconclusive');
    expect(result.raw_reason).toBeTruthy();
    expect(result.raw_reason).not.toContain(lsSecret);
    const logArtifact = result.artifacts?.find((a) => a.kind === 'log');
    expect(logArtifact).toBeDefined();
    expect(logArtifact!.data.toString('utf8')).not.toContain(lsSecret);
  });

  it('honors basket_hint category while still enforcing §1.8 exclusions', async () => {
    const bakeryRes = await executor.execute(
      makeLavkaJob({
        code: 'SAVE300',
        basket_hint_json: JSON.stringify({ min_order_minor: 10_000, category: 'bakery' }),
      }),
      new AbortController().signal,
    );
    expect(bakeryRes.outcome).toBe('applied');
    expect(fixture.state.addedProductIds).toEqual(['bread-1']);

    fixture.reset();
    const excludedHintRes = await executor.execute(
      makeLavkaJob({
        code: 'SAVE300',
        basket_hint_json: JSON.stringify({ min_order_minor: 10_000, category: 'alcohol' }),
      }),
      new AbortController().signal,
    );
    expect(excludedHintRes.outcome).toBe('applied');
    expect(fixture.state.addedProductIds).not.toContain('alc-wine');
    expect(fixture.state.addedProductIds).toContain('milk-1l');
  });

  it('uses mobile_web viewport (390x844) and Mobile Chrome User-Agent', async () => {
    fixture.reset({ preloadedSubtotalMinor: 50_000 });
    const platform: WebPlatform = 'mobile_web';
    const result = await executor.execute(
      makeLavkaJob({ platform, device_external_id: 'mobile-web-1' }),
      new AbortController().signal,
    );

    expect(result.outcome).toBe('applied');
    expect(fixture.state.lastUserAgent).toMatch(/Mobile/i);
    expect(fixture.state.lastUserAgent).toMatch(/Android/i);
    expect(fixture.state.lastViewport).toEqual({ width: 390, height: 844 });
  });

  it('blocks any POST to order creation or payment gateways via PaymentGuard', async () => {
    const parsed = parseStorageState(makeAuthState());
    expect(parsed.ok).toBe(true);
    if (!parsed.ok) return;

    const handle = await createSessionBrowserContext({
      browser,
      platform: 'web',
      storageState: parsed.state,
      logger: new Logger({ level: 'error', sink: () => {} }),
    });

    try {
      await handle.page.goto(`${fixture.url}/cart`, { waitUntil: 'domcontentloaded' });
      const blockedOrder = await handle.page.evaluate(async () => {
        try {
          await fetch('/lavka/v1/orders/v2/create', { method: 'POST', body: '{}' });
          return false;
        } catch {
          return true;
        }
      });
      const blockedPayment = await handle.page.evaluate(async () => {
        try {
          await fetch('https://yookassa.ru/api/v3/payments', { method: 'POST', body: '{}' });
          return false;
        } catch {
          return true;
        }
      });

      expect(blockedOrder).toBe(true);
      expect(blockedPayment).toBe(true);
      expect(handle.paymentGuard.blockedCount).toBe(2);
      expect(fixture.state.paymentEndpointHits).toBe(0);
    } finally {
      await handle.close();
    }
  });

  it('navigates real Lavka category-tile flow, dismisses popups, skips discounted card, parses /apply-promocode (applied & rejected), ignores promocodes-list, and cleans up', async () => {
    // 1. Live layout -> rejected (new_customers)
    fixture.reset({ mode: 'lavka_live_layout' });
    const rejectedRes = await executor.execute(
      makeLavkaJob({
        code: 'LAVKAPERF58',
        basket_hint_json: JSON.stringify({ min_order_minor: 90_000 }),
      }),
      new AbortController().signal,
    );

    expect(rejectedRes.outcome).toBe('rejected');
    expect(rejectedRes.reject_reason).toBe('new_customers');
    expect(rejectedRes.raw_reason).toBe('Этот промокод только для первого заказа в Лавке');
    expect(rejectedRes.session_health).toBe('ok');
    // Preferred non-discounted regular-cheese over discounted-milk
    expect(fixture.state.addedProductIds).toContain('regular-cheese');
    expect(fixture.state.addedProductIds).not.toContain('discounted-milk');
    expect(fixture.state.promoRemoveCount).toBe(1);
    expect(fixture.state.cartClearCount).toBe(1);
    expect(fixture.state.paymentEndpointHits).toBe(0);

    // 2. Live layout -> applied with detailed_prices discount despite noisy promocodes-list
    fixture.reset({ mode: 'lavka_live_layout' });
    const appliedRes = await executor.execute(
      makeLavkaJob({
        code: 'LAVKA250',
        basket_hint_json: JSON.stringify({ min_order_minor: 90_000 }),
      }),
      new AbortController().signal,
    );

    expect(appliedRes.outcome).toBe('applied');
    expect(appliedRes.discount_minor).toBe(25_000);
    expect(appliedRes.currency).toBe('RUB');
    expect(appliedRes.session_health).toBe('ok');
    expect(fixture.state.promoRemoveCount).toBe(1);
    expect(fixture.state.cartClearCount).toBe(1);
    expect(fixture.state.paymentEndpointHits).toBe(0);
  });

  it('detects real Lavka [data-testid="sign-in"] button as needs_reauth', async () => {
    fixture.reset({ mode: 'sign_in_button' });
    const result = await executor.execute(makeLavkaJob(), new AbortController().signal);

    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('needs_reauth');
    expect(result.session_health).toBe('needs_reauth');
  });

  it('never auto-dismisses login or SmartCaptcha iframe dialogs on storefront or /check', async () => {
    fixture.reset({ mode: 'login_modal' });
    const loginRes = await executor.execute(makeLavkaJob(), new AbortController().signal);
    expect(loginRes.outcome).toBe('inconclusive');
    expect(loginRes.inconclusive_reason).toBe('needs_reauth');
    expect(loginRes.session_health).toBe('needs_reauth');

    fixture.reset({ mode: 'captcha_modal_on_checkout' });
    const captchaRes = await executor.execute(
      makeLavkaJob({
        code: 'LAVKA250',
        basket_hint_json: JSON.stringify({ min_order_minor: 90_000 }),
      }),
      new AbortController().signal,
    );
    expect(captchaRes.outcome).toBe('inconclusive');
    expect(captchaRes.inconclusive_reason).toBe('captcha');
    expect(captchaRes.session_health).toBe('captcha');
    expect(fixture.state.cartClearCount).toBe(1);
  });
});
