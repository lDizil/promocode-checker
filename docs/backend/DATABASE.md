# Core DB

[BR-782](https://goddev.myjetbrains.com/youtrack/issue/BR-782) · [Базовая схема](../../backend/migrations/000001_core_schema.sql) · [Связи каталога](../../backend/migrations/000002_catalog_foreign_keys.sql) · [Локальный запуск](../../backend/README.md)

```mermaid
erDiagram
    MERCHANTS |o..o{ PROMO_CODES : "merchant_id"
    PROMO_CODES ||..o{ PROMO_CHECKS : "promo_code_id"
    MERCHANTS |o..o{ FEATURE_FLAGS : "scope_id при merchant"
    PROMO_CODES |o..o{ FEATURE_FLAGS : "scope_id при promo_code"

    MERCHANTS {
        uuid id PK
        text name
        text site_url
        text description "NULL"
    }

    PROMO_CODES {
        uuid id PK
        uuid merchant_id FK "NULL"
        text submitted_merchant_name "NULL"
        text code
        text category "NULL"
        text benefit_kind "NULL"
        numeric benefit_value "NULL"
        text currency "NULL"
        timestamptz valid_from "NULL"
        timestamptz valid_until "NULL"
        text customer_type
        text platform
        bigint min_order_minor "NULL"
        text min_order_currency "NULL"
        text[] include_products "NULL"
        text[] exclude_products "NULL"
        text target_url "NULL"
        text source_url "NULL"
        text publication_status
        timestamptz terms_updated_at
    }

    PROMO_CHECKS {
        uuid id PK
        uuid promo_code_id FK
        text method
        text status
        jsonb result "NULL"
        timestamptz created_at
        timestamptz started_at "NULL"
        timestamptz finished_at "NULL"
    }

    FEATURE_FLAGS {
        text scope
        uuid scope_id "NULL для global"
        text flag
        boolean enabled
    }

    USERS {
        uuid id PK
        text auth_subject UK
        text role
    }
```

Пометка `NULL` означает, что столбец необязателен. Внешние ключи не позволяют удалить магазин, пока на него ссылаются промокоды, или промокод, пока у него есть проверки. Магазины и коды с историей скрываем, а не физически удаляем. `feature_flags.scope_id` остаётся логической ссылкой: её таблицу определяет `scope`, а комбинация `(scope, scope_id, flag)` уникальна в том числе для глобальных записей без `scope_id`.

При обновлении с `000001` миграция `000002` проверяет уже записанные связи. Если есть ссылки на несуществующий магазин или промокод, миграция не применится и не изменит данные. Сначала исправляем такие ссылки, затем повторяем `migrate up`.

## Каталог

В первом релизе каталог содержит только промокоды: акции без кода не храним.

- `merchants`: название, сайт и короткое описание. Категория и ссылка применения относятся к промокоду, а не к магазину.
- `promo_codes`: код, магазин, категория, начало и конец действия, ссылка применения и ссылка на источник. Выгода — `percent`, `fixed` или `free_shipping`. Для фиксированной суммы нужна валюта; для бесплатной доставки сумму не заполняем.
- Условия: `customer_type` — `unknown / all / new / existing`; `platform` — `unknown / both / web / app`; минимальная сумма в минимальных единицах валюты и её валюта; списки включённых и исключённых товаров. `unknown` не значит «подходит всем».
- `publication_status`: `check_only` — сохранили только для проверки; `pending` — прислали на модерацию; `published` — показываем в каталоге, если разрешают флаги; `rejected` — не приняли. Присланный код можно сохранить без найденного магазина, с его названием. Для проверки и публикации нужен известный магазин.

## Проверки

Сам код хранится в `promo_codes`, из `promo_checks` ссылаемся на него обязательным `promo_code_id`. Если строки в каталоге нет, сначала сохраняем код со статусом `check_only`. Проверка ничего не публикует: в каталог проходят только неперсональные и неодноразовые коды после модерации. После первой проверки не меняем код или магазин у существующей записи: у другого кода свой ID.

- Метод: `manual / api`. Ручная проверка — запись уже полученного факта, а не задание для worker. Подключение проверок начинаем с веба; мобильные сценарии — следующий этап.
- Статус: `queued → running → applied / rejected / inconclusive`. Таймаут — `inconclusive`, не отказ магазина. `not_checked` вычисляем, когда подходящей проверки нет.
- В `result` сохраняем фактическую выгоду и контекст проверки либо код причины отказа или сбоя во внутреннем `result.reason_code`. Не храним данные аккаунта магазина или наполнение корзины.
- При изменении условий обновляем `terms_updated_at`. Для актуального результата сверяем контекст и время начала проверки, а не время получения ответа. Проверку прежних условий сохраняем в истории.
- Для просмотра анонимного результата используем случайный ID проверки. Публичный список не выдаёт ID, входные коды и результаты чужих непубличных проверок.

## Настройки и роли

- `feature_flags`: один флаг на `global / merchant / promo_code` и конкретный ID, если область не глобальная. `visible` скрывает из публичной выдачи без остановки фоновой работы, `check_button` управляет кнопкой, `auto_check` запрещает старт новых автопроверок. Правила применяет API; `false` любого применимого уровня сильнее локального `true`. Флаг не включает проверку, пока нет доступного способа.
- `users`: ID учётной записи из механизма входа и роль. `editor` ведёт каталог и вносит ручные результаты; `admin` также управляет флагами и доступом. Посетитель без входа не получает запись в этой таблице.
