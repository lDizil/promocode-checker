import http from 'node:http';
import type { AddressInfo } from 'node:net';

export type LavkaScenarioMode =
  | 'normal'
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
