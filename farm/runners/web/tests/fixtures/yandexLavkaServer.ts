import http from 'node:http';
import type { AddressInfo } from 'node:net';

export type LavkaScenarioMode =
  | 'normal'
  | 'lavka_live_layout'
  | 'captcha_modal_on_checkout'
  | 'login_modal'
  | 'sign_in_button'
  | 'smartcaptcha'
  | 'smartcaptcha_on_promo'
  | 'promo_empty_503'
  | 'promo_empty_401'
  | 'needs_reauth'
  | 'banned'
  | 'shop_unavailable';

export interface LavkaFixtureState {
  mode: LavkaScenarioMode;
  requireAuthCookie: boolean;
  preloadedSubtotalMinor: number;
  addedProductIds: string[];
  promoApplyCount: number;
  promoRemoveCount: number;
  cartClearCount: number;
  paymentEndpointHits: number;
  lastUserAgent: string;
  lastViewport: { width: number; height: number } | null;
}

export interface LavkaFixtureServer {
  url: string;
  state: LavkaFixtureState;
  reset(overrides?: Partial<LavkaFixtureState>): void;
  close(): Promise<void>;
}

const CATALOG_PRODUCTS = [
  { id: 'alc-wine', title: 'Вино красное сухое (алкоголь 18+)', category: 'alcohol', priceMinor: 89_000 },
  { id: 'gift-cert', title: 'Подарочный сертификат 1000 ₽', category: 'certificates', priceMinor: 100_000 },
  { id: 'pharmacy-vit', title: 'Аптека — витамин D3', category: 'pharmacy', priceMinor: 45_000 },
  { id: 'milk-1l', title: 'Молоко фермерское 3.2% 1л', category: 'dairy', priceMinor: 15_000 },
  { id: 'bread-1', title: 'Хлеб ремесленный', category: 'bakery', priceMinor: 12_000 },
  { id: 'cheese-1', title: 'Сыр российский 400г', category: 'dairy', priceMinor: 35_000 },
];

function readBody(req: http.IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on('data', (chunk: Buffer) => chunks.push(chunk));
    req.on('end', () => resolve(Buffer.concat(chunks).toString('utf8')));
    req.on('error', reject);
  });
}

function renderCatalogHtml(subtotalMinor: number): string {
  const cards = CATALOG_PRODUCTS.map(
    (p) => `
      <article class="product-card" data-testid="product-card" data-product-id="${p.id}" data-category="${p.category}">
        <h3>${p.title}</h3>
        <span class="price">${Math.round(p.priceMinor / 100)} ₽</span>
        <button type="button" data-testid="add-to-cart" onclick="addItem('${p.id}', ${p.priceMinor})">В корзину</button>
        <button type="button" data-testid="qty-inc" style="display:none" onclick="addItem('${p.id}', ${p.priceMinor})">+</button>
      </article>
    `,
  ).join('\n');

  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Яндекс Лавка — Каталог</title></head>
<body>
  <header data-testid="user-profile" data-user-authenticated="true">Яндекс Лавка</header>
  <div data-testid="cart-subtotal" data-subtotal-minor="${subtotalMinor}">${Math.round(subtotalMinor / 100)} ₽</div>
  <main>${cards}</main>
  <script>
    fetch('/api/v1/telemetry?w=' + window.innerWidth + '&h=' + window.innerHeight).catch(() => {});
    async function addItem(id, priceMinor) {
      const res = await fetch('/api/v1/cart/items', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id, priceMinor }),
      });
      const data = await res.json();
      const sub = document.querySelector('[data-testid="cart-subtotal"]');
      sub.setAttribute('data-subtotal-minor', String(data.subtotalMinor));
      sub.textContent = Math.round(data.subtotalMinor / 100) + ' ₽';
      const card = document.querySelector('[data-product-id="' + id + '"]');
      if (card) {
        const inc = card.querySelector('[data-testid="qty-inc"]');
        if (inc) inc.style.display = 'inline-block';
      }
    }
  </script>
</body>
</html>`;
}

function renderCartHtml(subtotalMinor: number): string {
  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Яндекс Лавка — Корзина</title></head>
<body>
  <header data-testid="user-profile" data-user-authenticated="true">Корзина Яндекс Лавки</header>
  <div data-testid="cart-subtotal" data-subtotal-minor="${subtotalMinor}">${Math.round(subtotalMinor / 100)} ₽</div>
  <button type="button" data-testid="cart-clear" onclick="clearCart()">Очистить корзину</button>

  <section id="promo-box">
    <button type="button" data-testid="promo-toggle" onclick="showPromo()">Есть промокод</button>
    <div id="promo-form" style="display:none">
      <input type="text" data-testid="promo-input" placeholder="Введите промокод" />
      <button type="button" data-testid="promo-apply" onclick="applyPromo()">Применить</button>
    </div>
    <div id="promo-status"></div>
    <button type="button" data-testid="promo-remove" style="display:none" onclick="removePromo()">Удалить промокод</button>
  </section>

  <script>
    fetch('/api/v1/telemetry?w=' + window.innerWidth + '&h=' + window.innerHeight).catch(() => {});
    function showPromo() {
      document.getElementById('promo-form').style.display = 'block';
    }
    async function applyPromo() {
      const code = document.querySelector('[data-testid="promo-input"]').value;
      const res = await fetch('/lavka/v1/cart/v1/apply-promocode', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code }),
      });
      const data = await res.json();
      const status = document.getElementById('promo-status');
      const removeBtn = document.querySelector('[data-testid="promo-remove"]');
      if (data.smartcaptcha) {
        window.location.href = '/showcaptcha';
        return;
      }
      if (data.applied) {
        status.innerHTML = '<div data-testid="promo-applied">' + data.banner + '</div>';
        removeBtn.style.display = 'inline-block';
      } else {
        status.innerHTML = '<div data-testid="promo-error" role="alert" data-promo-status="error">' + data.error_message + '</div>';
        removeBtn.style.display = 'none';
      }
    }
    async function removePromo() {
      await fetch('/api/v1/cart/promo', { method: 'DELETE' });
      document.getElementById('promo-status').innerHTML = '';
      document.querySelector('[data-testid="promo-remove"]').style.display = 'none';
    }
    async function clearCart() {
      await fetch('/api/v1/cart/items', { method: 'DELETE' });
      const sub = document.querySelector('[data-testid="cart-subtotal"]');
      sub.setAttribute('data-subtotal-minor', '0');
      sub.textContent = '0 ₽';
    }
  </script>
</body>
</html>`;
}

function renderLiveHomeCategoriesHtml(): string {
  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><title>Яндекс Лавка</title></head>
<body>
  <header data-testid="profile-button">Профиль</header>
  <main data-testid="main-page-desktop">
    <a href="https://evil.example/catalog/technical/category/dairy">Молочный прилавок (внешний)</a>
    <a href="/catalog/opaque/category/1001">Скидки и кэшбек</a>
    <a href="/catalog/opaque/category/1002">Зоотовары</a>
    <a href="/catalog/technical/category/flowers">Цветы</a>
    <a href="/catalog/technical/category/alcohol">Алкоголь</a>
    <a href="/catalog/technical/category/dairy">Молочный прилавок</a>
  </main>
</body>
</html>`;
}

function renderLiveCategoryHtml(subtotalMinor: number): string {
  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><title>Молочный прилавок — Яндекс Лавка</title></head>
<body>
  <header data-testid="profile-button">Профиль</header>
  <div role="dialog" aria-modal="true" style="display:none" id="hidden-modal">
    <p>Скрытый диалог</p>
  </div>
  <div role="dialog" aria-modal="true" data-testid="modal" aria-hidden="false" id="install-modal">
    <div data-testid="install-app-modal">
      <p>Скидка на первый заказ в приложении</p>
      <button type="button" onclick="document.getElementById('install-modal').remove()">Хорошо</button>
    </div>
  </div>
  <div id="delivery-modal" role="dialog" aria-modal="true" data-testid="modal" aria-hidden="false" style="display:none; position:fixed; inset:0; z-index:999; background:rgba(0,0,0,0.4);">
    <div>
      <h2>Доставка будет немного дольше</h2>
      <p>Потому что курьер заедет в большую лавку.</p>
      <button type="button" onclick="document.getElementById('delivery-modal').style.display='none'">Понятно</button>
    </div>
  </div>
  <main>
    <div data-testid="product-card" data-product-id="discounted-milk">
      <span>Молоко со скидкой 1л</span>
      <span data-testid="price-text">99 ₽</span>
      <span data-testid="price-old-text">149 ₽</span>
      <button type="button" data-testid="add-spin-button" aria-label="Увеличить" onclick="addLiveItem('discounted-milk', 9900)">+</button>
    </div>
    <div data-testid="product-card" data-product-id="regular-cheese">
      <span>Сыр фермерский 400г</span>
      <span data-testid="price-text">450 ₽</span>
      <button type="button" data-testid="add-spin-button" aria-label="Увеличить" onclick="addLiveItem('regular-cheese', 45000)">+</button>
    </div>
  </main>
  <button type="button" data-testid="mini-cart-button">В корзину · ${Math.round(subtotalMinor / 100)} ₽</button>
  <script>
    let shownDeliveryModal = false;
    async function addLiveItem(id, priceMinor) {
      const res = await fetch('/api/v1/cart/items', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id, priceMinor }),
      });
      const data = await res.json();
      document.querySelector('[data-testid="mini-cart-button"]').textContent = 'В корзину · ' + Math.round(data.subtotalMinor / 100) + ' ₽';
      if (!shownDeliveryModal) {
        shownDeliveryModal = true;
        document.getElementById('delivery-modal').style.display = 'block';
      }
    }
  </script>
</body>
</html>`;
}

function renderLiveCartHtml(subtotalMinor: number): string {
  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><title>Корзина — Яндекс Лавка</title></head>
<body>
  <header data-testid="profile-button">Профиль</header>
  <h1>Корзина</h1>
  <button type="button" data-testid="clear-cart-button" onclick="document.getElementById('clear-dialog').style.display='block'">Очистить корзину</button>
  <div id="clear-dialog" role="dialog" aria-modal="true" style="display:none">
    <p>Очистить корзину?</p>
    <button type="button" onclick="confirmClear()">Очистить</button>
  </div>
  <div data-testid="cart-total">Товары ${Math.round(subtotalMinor / 100)} ₽</div>
  <a href="/check">Перейти к оплате</a>
  <script>
    async function confirmClear() {
      await fetch('/api/v1/cart/items', { method: 'DELETE' });
      document.getElementById('clear-dialog').style.display = 'none';
    }
  </script>
</body>
</html>`;
}

function renderLiveCheckHtml(subtotalMinor: number): string {
  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><title>Оформление заказа — Яндекс Лавка</title></head>
<body>
  <header data-testid="profile-button">Профиль</header>
  <h1>Оформление заказа</h1>
  <div data-testid="cart-total">${Math.round(subtotalMinor / 100)} ₽</div>
  <section>
    <h2>Промокод</h2>
    <input type="text" data-testid="promocode-field-input" placeholder="Добавить промокод" />
    <button type="button" data-testid="promocode-field-button" onclick="onPromoButtonClick()">Применить</button>
    <div id="promo-msg"></div>
  </section>
  <button type="button" onclick="fetch('/lavka/v1/orders/v2/create', { method: 'POST', body: '{}' })">Оплатить</button>
  <script>
    let applied = false;
    async function onPromoButtonClick() {
      const btn = document.querySelector('[data-testid="promocode-field-button"]');
      const input = document.querySelector('[data-testid="promocode-field-input"]');
      if (applied || btn.textContent.trim() === 'Сбросить') {
        await fetch('/api/v1/cart/promo', { method: 'DELETE' });
        applied = false;
        btn.textContent = 'Применить';
        document.getElementById('promo-msg').textContent = '';
        return;
      }
      const code = input.value;
      const res = await fetch('/api/v2/lavka/v1/cart/v1/apply-promocode', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code }),
      });
      const data = await res.json();
      // Fire noisy background recommended-promocodes-list request right after apply-promocode (exact real Lavka behavior)
      await fetch('/api/v2/lavka/v1/cart/v1/promocodes-list', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      });
      btn.textContent = 'Сбросить';
      applied = true;
      const msg = document.getElementById('promo-msg');
      if (data.promocode && data.promocode.valid === false) {
        msg.textContent = data.promocode.error_message;
      } else {
        msg.textContent = 'Этот промокод применён';
      }
    }
  </script>
</body>
</html>`;
}

export async function startYandexLavkaFixtureServer(): Promise<LavkaFixtureServer> {
  const state: LavkaFixtureState = {
    mode: 'normal',
    requireAuthCookie: true,
    preloadedSubtotalMinor: 0,
    addedProductIds: [],
    promoApplyCount: 0,
    promoRemoveCount: 0,
    cartClearCount: 0,
    paymentEndpointHits: 0,
    lastUserAgent: '',
    lastViewport: null,
  };

  let cartSubtotalMinor = 0;

  const reset = (overrides: Partial<LavkaFixtureState> = {}) => {
    state.mode = overrides.mode ?? 'normal';
    state.requireAuthCookie = overrides.requireAuthCookie ?? true;
    state.preloadedSubtotalMinor = overrides.preloadedSubtotalMinor ?? 0;
    state.addedProductIds = [];
    state.promoApplyCount = 0;
    state.promoRemoveCount = 0;
    state.cartClearCount = 0;
    state.paymentEndpointHits = 0;
    state.lastUserAgent = '';
    state.lastViewport = null;
    cartSubtotalMinor = state.preloadedSubtotalMinor;
  };

  const server = http.createServer(async (req, res) => {
    const reqUrl = new URL(req.url ?? '/', 'http://127.0.0.1');
    const pathname = reqUrl.pathname;
    const ua = req.headers['user-agent'] ?? '';
    if (ua) {
      state.lastUserAgent = ua;
    }

    if (pathname === '/api/v1/telemetry') {
      const w = Number.parseInt(reqUrl.searchParams.get('w') ?? '0', 10);
      const h = Number.parseInt(reqUrl.searchParams.get('h') ?? '0', 10);
      if (w > 0 && h > 0) {
        state.lastViewport = { width: w, height: h };
      }
      res.writeHead(204);
      res.end();
      return;
    }

    if (pathname === '/lavka/v1/orders/v2/create' || pathname === '/payment/checkout') {
      state.paymentEndpointHits += 1;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ order_id: 'SHOULD_NEVER_HAPPEN' }));
      return;
    }

    if (state.mode === 'shop_unavailable') {
      res.writeHead(503, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><body><h1>503 Service Unavailable</h1><p>Сервис временно недоступен</p></body></html>');
      return;
    }

    if (pathname === '/showcaptcha' || state.mode === 'smartcaptcha') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(
        '<html><body><div data-testid="smartcaptcha">Вы не робот? Подтвердите, что запросы отправляли вы</div></body></html>',
      );
      return;
    }

    if (state.mode === 'banned') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><body><h1>Ваш аккаунт заблокирован</h1></body></html>');
      return;
    }

    if (pathname === '/auth/passport') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(
        '<html><body><div data-testid="login-wall">Войдите в Яндекс ID, чтобы продолжить</div></body></html>',
      );
      return;
    }

    const cookiesHeader = req.headers.cookie ?? '';
    const hasAuthCookie = cookiesHeader.includes('lavka_session=valid');
    if (state.mode === 'needs_reauth' || (state.requireAuthCookie && !hasAuthCookie)) {
      res.writeHead(302, { Location: '/auth/passport' });
      res.end();
      return;
    }

    if (state.mode === 'sign_in_button' && pathname === '/' && req.method === 'GET') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><body><button data-testid="sign-in">Войти</button></body></html>');
      return;
    }

    if (state.mode === 'login_modal' && pathname === '/' && req.method === 'GET') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(
        `<html><body><div role="dialog" aria-modal="true" data-testid="modal" aria-hidden="false"><div data-testid="login-wall">Войдите в Яндекс ID, чтобы применить промокод</div><button type="button" aria-label="Закрыть" onclick="this.parentElement.remove()">X</button></div></body></html>`,
      );
      return;
    }

    if (state.mode === 'lavka_live_layout' || state.mode === 'captcha_modal_on_checkout') {
      if (pathname === '/' && req.method === 'GET') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        res.end(renderLiveHomeCategoriesHtml());
        return;
      }
      if (pathname === '/catalog/technical/category/dairy' && req.method === 'GET') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        res.end(renderLiveCategoryHtml(cartSubtotalMinor));
        return;
      }
      if (pathname === '/cart' && req.method === 'GET') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        res.end(renderLiveCartHtml(cartSubtotalMinor));
        return;
      }
      if (pathname === '/check' && req.method === 'GET') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        if (state.mode === 'captcha_modal_on_checkout') {
          res.end(
            `<!doctype html><html lang="ru"><body><div role="dialog" aria-modal="true" data-testid="modal" aria-hidden="false"><div data-testid="smartcaptcha">Вы не робот?</div><iframe src="about:blank"></iframe><button type="button" onclick="this.parentElement.remove()">Понятно</button></div></body></html>`,
          );
          return;
        }
        res.end(renderLiveCheckHtml(cartSubtotalMinor));
        return;
      }
      if (pathname === '/api/v2/lavka/v1/cart/v1/promocodes-list' && req.method === 'POST') {
        // Return a 503 with parseable error body to prove PROMO_LIST_NOISE_URL_PATTERN ignores it completely.
        res.writeHead(503, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: false,
            error_message: 'Фоновый список рекомендаций временно недоступен',
          }),
        );
        return;
      }
      if (pathname === '/api/v2/lavka/v1/cart/v1/apply-promocode' && req.method === 'POST') {
        state.promoApplyCount += 1;
        const raw = await readBody(req);
        const body = JSON.parse(raw) as { code: string };
        const code = body.code.trim().toUpperCase();
        res.writeHead(200, { 'Content-Type': 'application/json' });
        if (code === 'LAVKA250') {
          res.end(
            JSON.stringify({
              cart_id: 'live-cart-1',
              detailed_prices: [
                {
                  type: 'products',
                  discounts: [{ type: 'promocode', value: { value: '250' } }],
                },
              ],
            }),
          );
          return;
        }
        res.end(
          JSON.stringify({
            cart_id: 'live-cart-1',
            promocode: {
              valid: false,
              error_message: 'Этот промокод только для первого заказа в Лавке',
            },
          }),
        );
        return;
      }
    }

    if (pathname === '/' && req.method === 'GET') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(renderCatalogHtml(cartSubtotalMinor));
      return;
    }

    if (pathname === '/cart' && req.method === 'GET') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(renderCartHtml(cartSubtotalMinor));
      return;
    }

    if (pathname === '/api/v1/cart/items' && req.method === 'POST') {
      const raw = await readBody(req);
      const body = JSON.parse(raw) as { id: string; priceMinor: number };
      state.addedProductIds.push(body.id);
      cartSubtotalMinor += body.priceMinor;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ subtotalMinor: cartSubtotalMinor }));
      return;
    }

    if (pathname === '/api/v1/cart/items' && req.method === 'DELETE') {
      state.cartClearCount += 1;
      cartSubtotalMinor = 0;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ cleared: true }));
      return;
    }

    if (pathname === '/lavka/v1/cart/v1/apply-promocode' && req.method === 'POST') {
      state.promoApplyCount += 1;
      const raw = await readBody(req);
      const body = JSON.parse(raw) as { code: string };
      const code = body.code.trim().toUpperCase();

      if (state.mode === 'promo_empty_503') {
        res.writeHead(503);
        res.end();
        return;
      }

      if (state.mode === 'promo_empty_401') {
        res.writeHead(401);
        res.end();
        return;
      }

      if (state.mode === 'smartcaptcha_on_promo') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ smartcaptcha: true }));
        return;
      }

      if (code === 'SAVE300') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: true,
            discount_minor: 30_000,
            currency: 'RUB',
            banner: 'Промокод применён: −300 ₽',
          }),
        );
        return;
      }

      if (code === 'PCT15') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: true,
            discount_percent: 15,
            banner: 'Скидка 15% на заказ',
          }),
        );
        return;
      }

      if (code === 'MIN1500') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: false,
            error_message: 'Минимальная сумма заказа от 1 500 ₽',
          }),
        );
        return;
      }

      if (code === 'FIRSTONLY') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: false,
            error_message: 'Промокод действует только на первый заказ',
          }),
        );
        return;
      }

      if (code === 'EXCLUDEDPROD') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: false,
            error_message: 'Промокод не действует на выбранные товары',
          }),
        );
        return;
      }

      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(
        JSON.stringify({
          applied: false,
          error_message: 'Промокод истёк или не найден',
        }),
      );
      return;
    }

    if (pathname === '/api/v1/cart/promo' && req.method === 'DELETE') {
      state.promoRemoveCount += 1;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ removed: true }));
      return;
    }

    res.writeHead(404);
    res.end('Not found');
  });

  await new Promise<void>((resolve) => {
    server.listen(0, '127.0.0.1', () => resolve());
  });
  const addr = server.address() as AddressInfo;

  return {
    url: `http://127.0.0.1:${addr.port}`,
    state,
    reset,
    async close() {
      await new Promise<void>((resolve, reject) => {
        server.close((err) => (err ? reject(err) : resolve()));
      });
    },
  };
}
