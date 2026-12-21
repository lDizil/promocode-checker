import { describe, expect, it } from 'vitest';
import { extractStructuredPromoPayload } from '../../src/adapters/storefrontHelpers.js';

describe('extractStructuredPromoPayload', () => {
  it('parses Yandex Lavka nested promocode rejection payload', () => {
    const res = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        cart_id: 'cfa44a10-3194-4b68-ae51-202669fe666a',
        promocode: {
          valid: false,
          error_message: 'Этот промокод только для первого заказа в Лавке',
        },
      },
    );

    expect(res).toMatchObject({
      status: 200,
      applied: false,
      message: 'Этот промокод только для первого заказа в Лавке',
    });
  });

  it('parses Yandex Lavka detailed_prices promocode discount on apply-promocode', () => {
    const res = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        cart_id: 'cfa44a10-3194-4b68-ae51-202669fe666a',
        detailed_prices: [
          {
            type: 'products',
            discounts: [
              { type: 'loyalty', value: { value: '13' } },
              { type: 'promocode', value: { value: '250.5' } },
            ],
          },
        ],
      },
    );

    expect(res).toMatchObject({
      status: 200,
      applied: true,
      discountMinor: 25_050,
      currency: 'RUB',
    });
  });

  it('parses nested cart.promocode object with string discount and percent', () => {
    const res = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        cart: {
          promocode: {
            status: 'valid',
            discount: '300',
            percent: '20',
            title: 'Скидка 20% по промокоду',
          },
        },
      },
    );

    expect(res).toMatchObject({
      status: 200,
      applied: true,
      discountMinor: 30_000,
      discountPercent: 20,
      currency: 'RUB',
      conditionsNote: 'Скидка 20% по промокоду',
    });
  });

  it('parses top-level promocode_discount object on apply-promocode', () => {
    const res = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        promocode_discount: { value: '150' },
      },
    );

    expect(res).toMatchObject({
      status: 200,
      applied: true,
      discountMinor: 15_000,
      currency: 'RUB',
    });
  });

  it('infers rejected on apply-promocode when only error_message is present', () => {
    const res = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        error_message: 'Промокод не найден',
      },
    );

    expect(res).toMatchObject({
      status: 200,
      applied: false,
      message: 'Промокод не найден',
    });
  });

  it('preserves flat storefront payload parsing and returns null for unrelated payloads', () => {
    const flat = extractStructuredPromoPayload('https://kuper.ru/api/v1/promo', 200, {
      applied: true,
      discount_minor: 50_000,
      currency: 'RUB',
    });
    expect(flat).toMatchObject({
      applied: true,
      discountMinor: 50_000,
      currency: 'RUB',
    });

    const unrelated = extractStructuredPromoPayload('https://lavka.yandex.ru/api/v1/promo-banner', 200, {
      items: [{ id: 1 }],
    });
    expect(unrelated).toBeNull();
  });

  it('does not treat percentage strings as RUB minor amounts or neutral message as rejection', () => {
    const pctStr = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        promocode: { valid: true, discount: '20%', percent: 20 },
      },
    );
    expect(pctStr).toMatchObject({
      applied: true,
      discountPercent: 20,
    });
    expect(pctStr?.discountMinor).toBeUndefined();

    const neutral = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        message: 'Бесплатная доставка активирована',
      },
    );
    expect(neutral?.applied).toBeUndefined();

    const nestedWithTopDiscount = extractStructuredPromoPayload(
      'https://lavka.yandex.ru/api/v2/lavka/v1/cart/v1/apply-promocode',
      200,
      {
        promocode: { valid: true },
        discount_rub: 150,
      },
    );
    expect(nestedWithTopDiscount).toMatchObject({
      applied: true,
      discountMinor: 15_000,
      currency: 'RUB',
    });
  });
});
