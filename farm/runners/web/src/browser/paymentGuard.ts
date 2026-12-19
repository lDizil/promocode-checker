import type { BrowserContext, Route } from 'playwright';
import { type Logger, sanitizeUrl } from '../logger.js';

export interface BlockedRequestRecord {
  method: string;
  url: string;
  reason: string;
  ts: string;
}

export interface PaymentGuardDecision {
  blocked: boolean;
  reason?: string;
}

const MUTATING_METHODS = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);
const CREATE_OR_SUBMIT_METHODS = new Set(['POST', 'PUT', 'PATCH']);

const BLOCKED_PAYMENT_HOSTS: readonly RegExp[] = [
  /(^|\.)yookassa\.ru$/i,
  /(^|\.)yoomoney\.ru$/i,
  /(^|\.)money\.yandex\.ru$/i,
  /(^|\.)pay\.yandex\.(ru|com)$/i,
  /(^|\.)trust(-test)?\.yandex\.(ru|com)$/i,
  /(^|\.)checkout\.yandex\.(ru|com)$/i,
  /(^|\.)sberpay\.ru$/i,
  /(^|\.)securepayments\.sberbank\.ru$/i,
  /(^|\.)payment\.sberbank\.ru$/i,
  /(^|\.)3dsec\.sberbank\.ru$/i,
  /(^|\.)ecomtest\.sberbank\.ru$/i,
  /(^|\.)securepay\.(tinkoff|tbank)\.ru$/i,
  /(^|\.)pay\.(tinkoff|tbank)\.ru$/i,
  /(^|\.)(qr|sbp)\.nspk\.ru$/i,
  /(^|\.)mirpay\.ru$/i,
  /(^|\.)pay\.(alfabank|vtb)\.ru$/i,
  /(^|\.)cloudpayments\.ru$/i,
  /(^|\.)paykeeper\.ru$/i,
  /(^|\.)robokassa\.ru$/i,
  /(^|\.)uniteller\.ru$/i,
  /(^|\.)payonline\.ru$/i,
  /(^|\.)rbsuat\.com$/i,
];

const BLOCKED_HOST_PATH_RULES: readonly RegExp[] = [
  /(^|\.)sberbank\.ru\/payment/i,
  /(^|\.)(tinkoff|tbank)\.ru\/payment/i,
];

const BLOCKED_MUTATING_PATH_PATTERNS: readonly RegExp[] = [
  // Direct & versioned order/checkout submission actions
  /\/orders?\/(?:v\d+\/)?(?:create|submit|confirm|place|commit|complete|pay|finish)(?:\/|$)/i,
  /\/grocery-orders\/(?:v\d+\/)?(?:create|submit|confirm|commit|pay)(?:\/|$)/i,
  /\/checkouts?\/(?:v\d+\/)?(?:create|submit|confirm|complete|place|order|pay|finish)(?:\/|$)/i,
  // RESTful ID-segmented order/checkout mutations (e.g. /api/v2/orders/{id}/complete)
  /\/orders?\/[^/]+\/(?:create|submit|confirm|place|commit|complete|pay|finish)(?:\/|$)/i,
  /\/grocery-orders\/[^/]+\/(?:create|submit|confirm|commit|pay)(?:\/|$)/i,
  /\/checkouts?\/[^/]+\/(?:create|submit|confirm|complete|place|order|pay|finish)(?:\/|$)/i,
  // Payments and card-binding routes
  /\/(?:api\/(?:v\d+|next\/v\d+)\/)?payments?(?:\/|$)/i,
  /\/pay(?:\/|$)/i,
  /\/billing\/pay(?:\/|$)/i,
  /\/sbp\/(?:pay|qr|create)(?:\/|$)/i,
  /\/(?:bind-card|card\/bind)(?:\/|$)/i,
];

// Bare REST order/checkout creation endpoints (e.g. POST /orders, POST /api/v3/orders, POST /api/v2/checkout).
const BLOCKED_BARE_ORDER_CREATE_PATTERNS: readonly RegExp[] = [
  /^(?:\/(?:api|lavka|next)(?:\/v\d+)?|\/v\d+)?\/(?:orders?|grocery-orders|checkouts?)\/?$/i,
];

export function classifyPaymentGuardRequest(method: string, rawUrl: string): PaymentGuardDecision {
  const upperMethod = method.toUpperCase();
  let parsed: URL;
  try {
    parsed = new URL(rawUrl);
  } catch {
    return { blocked: false };
  }

  const host = parsed.hostname.toLowerCase();
  const hostAndPath = `${host}${parsed.pathname}`;

  for (const hostPattern of BLOCKED_PAYMENT_HOSTS) {
    if (hostPattern.test(host)) {
      return { blocked: true, reason: `blocked_payment_gateway_host:${host}` };
    }
  }

  for (const rule of BLOCKED_HOST_PATH_RULES) {
    if (rule.test(hostAndPath)) {
      return { blocked: true, reason: `blocked_payment_gateway_path:${host}` };
    }
  }

  if (!MUTATING_METHODS.has(upperMethod)) {
    return { blocked: false };
  }

  const pathname = parsed.pathname;
  for (const pathPattern of BLOCKED_MUTATING_PATH_PATTERNS) {
    if (pathPattern.test(pathname)) {
      return { blocked: true, reason: `blocked_checkout_or_payment_mutation:${pathname}` };
    }
  }

  if (CREATE_OR_SUBMIT_METHODS.has(upperMethod)) {
    for (const barePattern of BLOCKED_BARE_ORDER_CREATE_PATTERNS) {
      if (barePattern.test(pathname)) {
        return { blocked: true, reason: `blocked_bare_order_creation:${pathname}` };
      }
    }
  }

  return { blocked: false };
}

export class PaymentGuard {
  private readonly blocked: BlockedRequestRecord[] = [];
  private readonly logger: Logger;

  constructor(logger: Logger) {
    this.logger = logger.child('payment-guard');
  }

  get blockedCount(): number {
    return this.blocked.length;
  }

  getBlockedRequests(): readonly BlockedRequestRecord[] {
    return this.blocked;
  }

  async install(context: BrowserContext): Promise<void> {
    await context.route('**/*', async (route: Route) => {
      const request = route.request();
      const method = request.method();
      const rawUrl = request.url();
      const decision = classifyPaymentGuardRequest(method, rawUrl);

      if (decision.blocked) {
        const cleanUrl = sanitizeUrl(rawUrl);
        const record: BlockedRequestRecord = {
          method: method.toUpperCase(),
          url: cleanUrl,
          reason: decision.reason ?? 'blocked_payment_route',
          ts: new Date().toISOString(),
        };
        this.blocked.push(record);
        this.logger.warn('blocked forbidden payment or order-creation request', {
          method: record.method,
          url: record.url,
          reason: record.reason,
          blocked_count: this.blocked.length,
        });
        await route.abort('blockedbyclient');
        return;
      }

      await route.continue();
    });
  }
}
