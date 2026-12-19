import { describe, expect, it } from 'vitest';
import { parseDiscount, parseRubPriceToMinor } from '../../src/adapters/discountParser.js';

describe('parseDiscount', () => {
  it('parses integer and decimal RUB discounts with spaces and NBSP', () => {
    expect(parseDiscount('-300 ₽')).toEqual({
      discountMinor: 30_000,
      currency: 'RUB',
    });

    expect(parseDiscount('− 500,50 руб.')).toEqual({
      discountMinor: 50_050,
      currency: 'RUB',
    });

    expect(parseDiscount('Скидка 1\u00a0250,25 ₽')).toEqual({
      discountMinor: 125_025,
      currency: 'RUB',
    });
  });

  it('parses percentage discounts', () => {
    expect(parseDiscount('Скидка 15%')).toEqual({
      discountPercent: 15,
    });

    expect(parseDiscount('-20,5% на заказ')).toEqual({
      discountPercent: 20.5,
    });
  });

  it('parses combined percent and RUB discount without confusing min-order thresholds', () => {
    expect(parseDiscount('Скидка 15% (−300 ₽) от 1 500 ₽')).toEqual({
      discountMinor: 30_000,
      currency: 'RUB',
      discountPercent: 15,
    });

    expect(parseDiscount('Промокод применён: скидка 400 ₽ от 2000 ₽')).toEqual({
      discountMinor: 40_000,
      currency: 'RUB',
    });
  });

  it('parses free delivery banners', () => {
    expect(parseDiscount('Бесплатная доставка')).toEqual({
      appliedConditionsNote: 'Бесплатная доставка',
    });

    expect(parseDiscount('Бесплатная доставка (−199 ₽)')).toEqual({
      discountMinor: 19_900,
      currency: 'RUB',
      appliedConditionsNote: 'Бесплатная доставка',
    });
  });

  it('parses RUB cart subtotals into minor units', () => {
    expect(parseRubPriceToMinor('Итого: 1\u00a0490 ₽')).toBe(149_000);
    expect(parseRubPriceToMinor('599,90 руб.')).toBe(59_990);
  });
});
