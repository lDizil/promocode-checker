import { describe, expect, it } from 'vitest';
import { classifyPaymentGuardRequest } from '../../src/browser/paymentGuard.js';

describe('classifyPaymentGuardRequest', () => {
  const mustBlock: Array<[string, string]> = [
    ['POST', 'https://lavka.yandex.ru/lavka/v1/orders/v2/create'],
    ['POST', 'https://lavka.yandex.ru/grocery-orders/v1/submit'],
    ['POST', 'https://kuper.ru/api/v2/orders/complete'],
    ['POST', 'https://kuper.ru/api/v2/orders/abc-123/complete'],
    ['PUT', 'https://kuper.ru/api/v1/checkouts/xyz/confirm'],
    ['PATCH', 'https://lavka.yandex.ru/orders/ord-99/pay'],
    ['POST', 'https://kuper.ru/api/v3/orders'],
    ['POST', 'https://lavka.yandex.ru/orders'],
    ['POST', 'https://lavka.yandex.ru/lavka/v1/orders'],
    ['POST', 'https://kuper.ru/api/v2/checkout'],
    ['POST', 'https://kuper.ru/api/next/v1/checkout/complete'],
    ['POST', 'https://kuper.ru/checkout/confirm'],
    ['PUT', 'https://kuper.ru/checkout/pay'],
    ['POST', 'https://kuper.ru/api/v3/payments'],
    ['PATCH', 'https://lavka.yandex.ru/order/create'],
    ['POST', 'https://lavka.yandex.ru/checkout/complete'],
    ['POST', 'https://yookassa.ru/api/v3/payments'],
    ['GET', 'https://yookassa.ru/checkout/payments/v2/contract'],
    ['GET', 'https://pay.yandex.ru/web/checkout'],
    ['POST', 'https://trust.yandex.ru/checks/binding'],
    ['GET', 'https://securepayments.sberbank.ru/payment/merchants/sbersafe'],
    ['GET', 'https://www.sberbank.ru/payment/init'],
    ['POST', 'https://www.tinkoff.ru/payment/init'],
    ['GET', 'https://sberpay.ru/pay/123'],
    ['GET', 'https://qr.nspk.ru/AS10000'],
    ['GET', 'https://mirpay.ru/pay'],
  ];

  for (const [method, url] of mustBlock) {
    it(`blocks ${method} ${url}`, () => {
      const decision = classifyPaymentGuardRequest(method, url);
      expect(decision.blocked).toBe(true);
    });
  }

  const mustAllow: Array<[string, string]> = [
    ['GET', 'https://lavka.yandex.ru/'],
    ['GET', 'https://lavka.yandex.ru/cart'],
    ['POST', 'https://lavka.yandex.ru/api/v1/cart/items'],
    ['POST', 'https://lavka.yandex.ru/lavka/v1/cart/v1/apply-promocode'],
    ['DELETE', 'https://lavka.yandex.ru/api/v1/cart/promo'],
    ['GET', 'https://kuper.ru/cart'],
    ['POST', 'https://kuper.ru/api/v2/cart/items'],
    ['POST', 'https://kuper.ru/api/v2/orders/promo'],
    ['DELETE', 'https://kuper.ru/api/v2/orders/promo'],
    ['POST', 'https://kuper.ru/api/v2/orders/abc-123/promotions'],
    ['DELETE', 'https://kuper.ru/api/v2/orders/abc-123/promotions'],
    ['POST', 'https://lavka.yandex.ru/api/v1/cart/promo'],
    ['GET', 'https://kuper.ru/api/v3/orders'],
    ['POST', 'https://kuper.ru/api/v2/coupons/apply'],
    ['POST', 'https://lavka.yandex.ru/api/v1/discount/check'],
  ];

  for (const [method, url] of mustAllow) {
    it(`allows ${method} ${url}`, () => {
      const decision = classifyPaymentGuardRequest(method, url);
      expect(decision.blocked).toBe(false);
    });
  }
});
