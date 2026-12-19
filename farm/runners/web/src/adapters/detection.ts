import type { Page } from 'playwright';
import type { AdapterOutcome, BasketHint } from './types.js';

export const DEFAULT_TARGET_SUBTOTAL_MINOR = 50_000; // 500 RUB fallback if no basket_hint

const EXCLUDED_ITEM_PATTERN =
  /(алкогол|пиво|вино|водк|виски|коньяк|сидр|табак|сигарет|вейп|стики|сертификат|подарочн\p{L}*\s+карт|молочн\p{L}*\s+смес|смес\p{L}*\s+детск|аптек|лекарств|таблетк|магазин\s+яндекса|товары\s+для\s+взрослых|18\+|по\s+пути)/iu;

const CAPTCHA_URL_PATTERN = /(showcaptcha|smartcaptcha|checkcaptcha|\/exhkqyad|challenge-platform)/i;

const CAPTCHA_TEXT_PATTERN =
  /(вы\s+не\s+робот|подтвердите,?\s+что\s+запросы\s+отправляли\s+вы|подтвердите,?\s+что\s+вы\s+не\s+робот|smartcaptcha|qrator|checking\s+your\s+browser|access\s+denied.*qrator|проверка\s+безопасности|введите\s+символы\s+с\s+картинки)/i;

const BANNED_TEXT_PATTERN =
  /(ваш\s+аккаунт\s+заблокирован|аккаунт\s+заблокирован|уч[её]тная\s+запись\s+заблокирована|доступ\s+к\s+аккаунту\s+ограничен|account\s+(?:is\s+)?banned|account\s+blocked)/i;

const SHOP_UNAVAILABLE_TEXT_PATTERN =
  /(сервис\s+временно\s+недоступен|магазин\s+временно\s+недоступен|технические\s+работы|сайт\s+временно\s+недоступен|502\s+bad\s+gateway|503\s+service\s+unavailable|504\s+gateway\s+timeout)/i;

export function parseBasketHint(rawJson: string): BasketHint {
  const trimmed = rawJson.trim();
  if (!trimmed) {
    return {};
  }
  try {
    const parsed = JSON.parse(trimmed) as Record<string, unknown>;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {};
    }
    const hint: BasketHint = {};
    if (typeof parsed.min_order_minor === 'number' && Number.isFinite(parsed.min_order_minor) && parsed.min_order_minor > 0) {
      hint.minOrderMinor = Math.round(parsed.min_order_minor);
    } else if (typeof parsed.min_order_rub === 'number' && Number.isFinite(parsed.min_order_rub) && parsed.min_order_rub > 0) {
      hint.minOrderMinor = Math.round(parsed.min_order_rub * 100);
    }
    if (typeof parsed.category === 'string' && parsed.category.trim()) {
      hint.category = parsed.category.trim();
    }
    if (typeof parsed.retailer === 'string' && parsed.retailer.trim()) {
      hint.retailer = parsed.retailer.trim();
    }
    return hint;
  } catch {
    return {};
  }
}

export function isExcludedItemTitle(title: string): boolean {
  return EXCLUDED_ITEM_PATTERN.test(title);
}

export function isServicePipeChallengeUrl(url: string): boolean {
  return /\/exhkqyad/i.test(url);
}

export type ServicePipeChallengeState = 'clear' | 'challenge' | 'navigating';

export async function getServicePipeChallengeState(page: Page): Promise<ServicePipeChallengeState> {
  if (isServicePipeChallengeUrl(page.url())) {
    return 'challenge';
  }
  try {
    const hasChallenge = await page.evaluate(() => {
      const meta = document.querySelector('meta[http-equiv="refresh" i]');
      const content = meta?.getAttribute('content') ?? '';
      return /exhkqyad/i.test(content) || Boolean(document.querySelector('[data-servicepipe-challenge]'));
    });
    return hasChallenge ? 'challenge' : 'clear';
  } catch {
    // Execution context destroyed typically means a meta-refresh / JS redirect is actively in flight.
    return 'navigating';
  }
}

export async function isServicePipeChallengePage(page: Page): Promise<boolean> {
  return (await getServicePipeChallengeState(page)) !== 'clear';
}

export async function detectPageBlockingState(
  page: Page,
  httpStatus?: number | null,
): Promise<AdapterOutcome | null> {
  if (httpStatus !== undefined && httpStatus !== null && httpStatus >= 500) {
    return {
      outcome: 'inconclusive',
      inconclusiveReason: 'shop_unavailable',
      sessionHealth: 'ok',
      rawReason: `HTTP ${httpStatus} from merchant storefront`,
    };
  }

  const currentUrl = page.url();
  if (CAPTCHA_URL_PATTERN.test(currentUrl)) {
    return {
      outcome: 'inconclusive',
      inconclusiveReason: 'captcha',
      sessionHealth: 'captcha',
      rawReason: 'Anti-bot captcha or JS challenge detected in URL',
    };
  }

  try {
    const snapshot = await page.evaluate(() => {
      const hasSmartCaptcha = Boolean(
        document.querySelector(
          'iframe[src*="smartcaptcha" i], [class*="SmartCaptcha" i], form[action*="checkcaptcha" i], [data-testid="smartcaptcha"], [data-captcha="true"]',
        ),
      );
      const hasServicePipe = Boolean(
        document.querySelector('meta[http-equiv="refresh" i][content*="exhkqyad" i], [data-servicepipe-challenge]'),
      );
      const bodyText = (document.body?.innerText ?? '').slice(0, 4000);
      return { hasSmartCaptcha, hasServicePipe, bodyText };
    });

    if (snapshot.hasSmartCaptcha || snapshot.hasServicePipe || CAPTCHA_TEXT_PATTERN.test(snapshot.bodyText)) {
      return {
        outcome: 'inconclusive',
        inconclusiveReason: 'captcha',
        sessionHealth: 'captcha',
        rawReason: 'Anti-bot challenge or captcha displayed on storefront',
      };
    }

    if (BANNED_TEXT_PATTERN.test(snapshot.bodyText)) {
      return {
        outcome: 'inconclusive',
        inconclusiveReason: 'session_banned',
        sessionHealth: 'banned',
        rawReason: 'Test account reported as blocked or restricted',
      };
    }

    if (SHOP_UNAVAILABLE_TEXT_PATTERN.test(snapshot.bodyText)) {
      return {
        outcome: 'inconclusive',
        inconclusiveReason: 'shop_unavailable',
        sessionHealth: 'ok',
        rawReason: 'Merchant storefront temporarily unavailable',
      };
    }
  } catch {
    // Ignore transient evaluation errors during redirects.
  }

  return null;
}

export function throwIfAborted(signal: AbortSignal): void {
  if (signal.aborted) {
    throw signal.reason instanceof Error ? signal.reason : new Error('Job aborted');
  }
}

export async function waitWithSignal(ms: number, signal: AbortSignal): Promise<void> {
  if (ms <= 0) {
    return;
  }
  throwIfAborted(signal);
  await new Promise<void>((resolve, reject) => {
    const onAbort = () => {
      clearTimeout(timer);
      reject(signal.reason instanceof Error ? signal.reason : new Error('Job aborted'));
    };
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', onAbort);
      resolve();
    }, ms);
    timer.unref?.();
    signal.addEventListener('abort', onAbort, { once: true });
  });
}
