import { afterAll, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { type Browser, chromium } from 'playwright';
import { createDefaultAdapterRegistry } from '../../src/adapters/registry.js';
import { PlaywrightJobExecutor } from '../../src/browser/executor.js';
import { createSessionBrowserContext, parseStorageState } from '../../src/browser/sessionContext.js';
import { REQUIRED_CHROME_ARG } from '../../src/config.js';
import { Logger } from '../../src/logger.js';
import type { FarmJobLease } from '../../src/types.js';
import { type KuperFixtureServer, startKuperFixtureServer } from '../fixtures/kuperServer.js';

function makeKuperAuthState(cookieValue = 'valid'): string {
  return JSON.stringify({
    cookies: [
      {
        name: 'kuper_auth',
        value: cookieValue,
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

function makeKuperJob(overrides: Partial<FarmJobLease> = {}): FarmJobLease {
  return {
    job_id: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
    merchant_slug: 'kuper',
    code: 'KUPER500',
    platform: 'web',
    customer_type: 'existing',
    region: 'RU-MOW',
    basket_hint_json: JSON.stringify({ min_order_minor: 35_000 }),
    timeout_sec: 30,
    session_id: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd',
    auth_state_json: makeKuperAuthState(),
    proxy_url: '',
    device_external_id: 'web-1',
    lease_expires_unix_ms: Date.now() + 45_000,
    ...overrides,
  };
}

describe('KuperAdapter (real Playwright)', () => {
  let browser: Browser;
  let fixture: KuperFixtureServer;
  let executor: PlaywrightJobExecutor;

  beforeAll(async () => {
    fixture = await startKuperFixtureServer();
    browser = await chromium.launch({ headless: true, args: [REQUIRED_CHROME_ARG] });
    executor = new PlaywrightJobExecutor({
      browser,
      registry: createDefaultAdapterRegistry(),
      logger: new Logger({ level: 'error', sink: () => {} }),
      adapterOverrides: {
        kuper: { baseUrl: fixture.url, challengeWaitMs: 800 },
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

  it('applies promo code, skips excluded alcohol product, and cleans up in finally', async () => {
    const result = await executor.execute(makeKuperJob({ code: 'KUPER500' }), new AbortController().signal);

    expect(result.outcome).toBe('applied');
    expect(result.discount_minor).toBe(50_000);
    expect(result.currency).toBe('RUB');
    expect(result.session_health).toBe('ok');

    expect(fixture.state.addedProductIds).not.toContain('alc-beer');
    expect(fixture.state.addedProductIds).toContain('apples-1kg');
    expect(fixture.state.promoRemoveCount).toBe(1);
    expect(fixture.state.cartClearCount).toBe(1);
    expect(fixture.state.paymentEndpointHits).toBe(0);
  });

  it.each([
    ['OLDKUPER', 'expired'],
    ['MIN2000', 'min_order'],
    ['REGIONONLY', 'region_unavailable'],
    ['NOSTACK', 'not_stackable'],
  ] as const)('classifies rejected code %s as %s', async (code, expectedReason) => {
    fixture.reset({ preloadedSubtotalMinor: 60_000 });
    const result = await executor.execute(makeKuperJob({ code }), new AbortController().signal);

    expect(result.outcome).toBe('rejected');
    expect(result.reject_reason).toBe(expectedReason);
    expect(result.raw_reason).toBeTruthy();
    expect(result.session_health).toBe('ok');
  });

  it('waits briefly for resolving ServicePipe /exhkqyad JS challenge and completes check', async () => {
    fixture.reset({ mode: 'servicepipe_autopass', preloadedSubtotalMinor: 50_000 });
    const result = await executor.execute(makeKuperJob({ code: 'KUPER500' }), new AbortController().signal);

    expect(fixture.state.challengePassCount).toBe(1);
    expect(result.outcome).toBe('applied');
    expect(result.discount_minor).toBe(50_000);
    expect(fixture.state.promoRemoveCount).toBe(1);
  });

  it('returns inconclusive/captcha when ServicePipe /exhkqyad stays stuck', async () => {
    fixture.reset({ mode: 'servicepipe_stuck' });
    const result = await executor.execute(makeKuperJob(), new AbortController().signal);

    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('captcha');
    expect(result.session_health).toBe('captcha');
    expect(result.artifacts?.some((a) => a.kind === 'screenshot' && a.content_type === 'image/png')).toBe(
      true,
    );
  });

  it('detects unauthenticated login prompt as needs_reauth', async () => {
    fixture.reset({ mode: 'needs_reauth' });
    const result = await executor.execute(
      makeKuperJob({ auth_state_json: makeKuperAuthState('invalid') }),
      new AbortController().signal,
    );

    expect(result.outcome).toBe('inconclusive');
    expect(result.inconclusive_reason).toBe('needs_reauth');
    expect(result.session_health).toBe('needs_reauth');
  });

  it('applies mobile_web profile and blocks Kuper checkout completion route via PaymentGuard', async () => {
    fixture.reset({ preloadedSubtotalMinor: 50_000 });
    const result = await executor.execute(
      makeKuperJob({ platform: 'mobile_web', device_external_id: 'mobile-web-1' }),
      new AbortController().signal,
    );
    expect(result.outcome).toBe('applied');
    expect(fixture.state.lastViewport).toEqual({ width: 390, height: 844 });
    expect(fixture.state.lastUserAgent).toMatch(/Mobile/i);

    const parsed = parseStorageState(makeKuperAuthState());
    if (!parsed.ok) throw new Error('expected valid storage state');
    const handle = await createSessionBrowserContext({
      browser,
      platform: 'mobile_web',
      storageState: parsed.state,
      logger: new Logger({ level: 'error', sink: () => {} }),
    });
    try {
      await handle.page.goto(`${fixture.url}/cart`, { waitUntil: 'domcontentloaded' });
      const blockedCheckout = await handle.page.evaluate(async () => {
        try {
          await fetch('/api/v2/checkout/complete', { method: 'POST', body: '{}' });
          return false;
        } catch {
          return true;
        }
      });
      expect(blockedCheckout).toBe(true);
      expect(handle.paymentGuard.blockedCount).toBe(1);
      expect(fixture.state.paymentEndpointHits).toBe(0);
    } finally {
      await handle.close();
    }
  });
});
