import { describe, expect, it } from 'vitest';
import { classifyRejectReason } from '../../src/adapters/reasonClassifier.js';

describe('classifyRejectReason', () => {
  const cases: Array<[string, string]> = [
    ['Промокод истёк', 'expired'],
    ['Срок действия промокода закончился', 'expired'],
    ['Промокод не найден или недействителен', 'expired'],
    ['Лимит активаций исчерпан', 'expired'],
    ['Минимальная сумма заказа 1 500 ₽', 'min_order'],
    ['Добавьте товаров на 350 ₽ для применения промокода', 'min_order'],
    ['Действует при заказе от 2000 ₽', 'min_order'],
    ['Промокод действует только на первый заказ', 'new_customers'],
    ['Доступен только для новых пользователей — вы уже делали заказы', 'new_customers'],
    ['Промокод не действует на выбранные товары', 'products'],
    ['В корзине нет подходящих товаров, категория исключена', 'products'],
    ['Промокод не суммируется с другими акциями', 'not_stackable'],
    ['В заказе уже применена другая скидка', 'not_stackable'],
    ['Текущая скидка выгоднее этого промокода', 'smaller_discount'],
    ['Скидка меньше текущей', 'smaller_discount'],
    ['Промокод не действует в вашем регионе', 'region_unavailable'],
    ['Промокод недоступен в вашем городе', 'region_unavailable'],
    ['Неизвестная техническая причина отказа', 'other'],
  ];

  for (const [message, expected] of cases) {
    it(`maps "${message}" -> ${expected}`, () => {
      const classified = classifyRejectReason(message);
      expect(classified.rejectReason).toBe(expected);
      expect(classified.rawReason).toBe(message);
    });
  }

  it('truncates raw_reason cleanly to <= 500 chars', () => {
    const longMsg = `Промокод не найден: ${'x'.repeat(700)}`;
    const classified = classifyRejectReason(longMsg);
    expect(classified.rejectReason).toBe('expired');
    expect(classified.rawReason.length).toBeLessThanOrEqual(500);
    expect(classified.rawReason.endsWith('…')).toBe(true);
  });
});
