import http from 'node:http';
import type { AddressInfo } from 'node:net';

export type KuperScenarioMode =
  | 'normal'
  | 'servicepipe_autopass'
  | 'servicepipe_stuck'
  | 'needs_reauth'
  | 'shop_unavailable';

export interface KuperFixtureState {
  mode: KuperScenarioMode;
  requireAuthCookie: boolean;
  preloadedSubtotalMinor: number;
  addedProductIds: string[];
  promoApplyCount: number;
  promoRemoveCount: number;
  cartClearCount: number;
  paymentEndpointHits: number;
  challengePassCount: number;
  lastUserAgent: string;
  lastViewport: { width: number; height: number } | null;
}

export interface KuperFixtureServer {
  url: string;
  state: KuperFixtureState;
  reset(overrides?: Partial<KuperFixtureState>): void;
  close(): Promise<void>;
}

const KUPER_PRODUCTS = [
  { id: 'alc-beer', title: 'Пиво светлое 0.5л (18+)', category: 'alcohol', priceMinor: 12_000 },
  { id: 'apples-1kg', title: 'Яблоки сезонные 1кг', category: 'produce', priceMinor: 25_000 },
  { id: 'pasta-1', title: 'Макароны из твёрдых сортов 500г', category: 'grocery', priceMinor: 18_000 },
];

function readBody(req: http.IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on('data', (chunk: Buffer) => chunks.push(chunk));
    req.on('end', () => resolve(Buffer.concat(chunks).toString('utf8')));
    req.on('error', reject);
  });
}

function renderCatalogHtml(subtotalMinor: number, authenticated: boolean): string {
  const authHeader = authenticated
    ? '<header data-testid="user-profile" data-user-authenticated="true">Купер — Пятёрочка / Лента</header>'
    : '<header><button data-testid="login-button">Войти</button></header>';

  const cards = KUPER_PRODUCTS.map(
    (p) => `
      <div class="product-card" data-testid="product-card" data-product-id="${p.id}" data-category="${p.category}">
        <h3>${p.title}</h3>
        <span>${Math.round(p.priceMinor / 100)} ₽</span>
        <button type="button" data-testid="add-to-cart" onclick="addItem('${p.id}', ${p.priceMinor})">В корзину</button>
        <button type="button" data-testid="qty-inc" style="display:none" onclick="addItem('${p.id}', ${p.priceMinor})">+</button>
      </div>
    `,
  ).join('\n');

  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Купер — Каталог</title></head>
<body>
  ${authHeader}
  <div data-testid="cart-subtotal" data-subtotal-minor="${subtotalMinor}">${Math.round(subtotalMinor / 100)} ₽</div>
  <main>${cards}</main>
  <script>
    fetch('/api/v2/telemetry?w=' + window.innerWidth + '&h=' + window.innerHeight).catch(() => {});
    async function addItem(id, priceMinor) {
      const res = await fetch('/api/v2/cart/items', {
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

function renderCartHtml(subtotalMinor: number, authenticated: boolean): string {
  if (!authenticated) {
    return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Купер — Корзина</title></head>
<body>
  <div data-testid="login-wall">Войдите, чтобы применить промокод</div>
  <button data-testid="login-button">Войти по Сбер ID</button>
</body>
</html>`;
  }

  return `<!doctype html>
<html lang="ru">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Купер — Корзина</title></head>
<body>
  <header data-testid="user-profile" data-user-authenticated="true">Корзина Купер</header>
  <div data-testid="cart-subtotal" data-subtotal-minor="${subtotalMinor}">${Math.round(subtotalMinor / 100)} ₽</div>
  <button type="button" data-testid="cart-clear" onclick="clearCart()">Очистить корзину</button>

  <section id="kuper-promo">
    <input type="text" data-testid="promo-input" placeholder="Промокод" />
    <button type="button" data-testid="promo-apply" onclick="applyPromo()">Применить</button>
    <div id="promo-status"></div>
    <button type="button" data-testid="promo-remove" style="display:none" onclick="removePromo()">Удалить промокод</button>
  </section>

  <script>
    fetch('/api/v2/telemetry?w=' + window.innerWidth + '&h=' + window.innerHeight).catch(() => {});
    async function applyPromo() {
      const code = document.querySelector('[data-testid="promo-input"]').value;
      const res = await fetch('/api/v2/orders/promo', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code }),
      });
      const data = await res.json();
      const status = document.getElementById('promo-status');
      const removeBtn = document.querySelector('[data-testid="promo-remove"]');
      if (data.applied) {
        status.innerHTML = '<div data-testid="promo-applied">' + data.banner + '</div>';
        removeBtn.style.display = 'inline-block';
      } else {
        status.innerHTML = '<div data-testid="promo-error" role="alert" data-promo-status="error">' + data.error_message + '</div>';
        removeBtn.style.display = 'none';
      }
    }
    async function removePromo() {
      await fetch('/api/v2/orders/promo', { method: 'DELETE' });
      document.getElementById('promo-status').innerHTML = '';
      document.querySelector('[data-testid="promo-remove"]').style.display = 'none';
    }
    async function clearCart() {
      await fetch('/api/v2/cart/items', { method: 'DELETE' });
      const sub = document.querySelector('[data-testid="cart-subtotal"]');
      sub.setAttribute('data-subtotal-minor', '0');
      sub.textContent = '0 ₽';
    }
  </script>
</body>
</html>`;
}

export async function startKuperFixtureServer(): Promise<KuperFixtureServer> {
  const state: KuperFixtureState = {
    mode: 'normal',
    requireAuthCookie: true,
    preloadedSubtotalMinor: 0,
    addedProductIds: [],
    promoApplyCount: 0,
    promoRemoveCount: 0,
    cartClearCount: 0,
    paymentEndpointHits: 0,
    challengePassCount: 0,
    lastUserAgent: '',
    lastViewport: null,
  };

  let cartSubtotalMinor = 0;

  const reset = (overrides: Partial<KuperFixtureState> = {}) => {
    state.mode = overrides.mode ?? 'normal';
    state.requireAuthCookie = overrides.requireAuthCookie ?? true;
    state.preloadedSubtotalMinor = overrides.preloadedSubtotalMinor ?? 0;
    state.addedProductIds = [];
    state.promoApplyCount = 0;
    state.promoRemoveCount = 0;
    state.cartClearCount = 0;
    state.paymentEndpointHits = 0;
    state.challengePassCount = 0;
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

    if (pathname === '/api/v2/telemetry') {
      const w = Number.parseInt(reqUrl.searchParams.get('w') ?? '0', 10);
      const h = Number.parseInt(reqUrl.searchParams.get('h') ?? '0', 10);
      if (w > 0 && h > 0) {
        state.lastViewport = { width: w, height: h };
      }
      res.writeHead(204);
      res.end();
      return;
    }

    if (pathname === '/api/v2/checkout/complete' || pathname === '/api/v2/payments') {
      state.paymentEndpointHits += 1;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ order_id: 'SHOULD_NEVER_HAPPEN' }));
      return;
    }

    if (state.mode === 'shop_unavailable') {
      res.writeHead(502, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><body>502 Bad Gateway</body></html>');
      return;
    }

    const cookiesHeader = req.headers.cookie ?? '';
    const hasChallengeClearance = cookiesHeader.includes('sp_clear=1');

    if (
      (state.mode === 'servicepipe_autopass' || state.mode === 'servicepipe_stuck') &&
      !hasChallengeClearance &&
      pathname !== '/exhkqyad'
    ) {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><head><meta http-equiv="refresh" content="0; url=/exhkqyad"></head><body>Redirecting...</body></html>');
      return;
    }

    if (pathname === '/exhkqyad') {
      if (state.mode === 'servicepipe_autopass') {
        state.challengePassCount += 1;
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        res.end(
          `<html><body><div data-servicepipe-challenge="true">Checking browser...</div>
          <script>setTimeout(() => { document.cookie = 'sp_clear=1; path=/'; window.location.href = '/'; }, 120);</script>
          </body></html>`,
        );
        return;
      }
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end('<html><body><div data-servicepipe-challenge="true">Проверка безопасности...</div></body></html>');
      return;
    }

    const authenticated =
      state.mode !== 'needs_reauth' && (!state.requireAuthCookie || cookiesHeader.includes('kuper_auth=valid'));

    if (pathname === '/' && req.method === 'GET') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(renderCatalogHtml(cartSubtotalMinor, authenticated));
      return;
    }

    if (pathname === '/cart' && req.method === 'GET') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(renderCartHtml(cartSubtotalMinor, authenticated));
      return;
    }

    if (pathname === '/api/v2/cart/items' && req.method === 'POST') {
      const raw = await readBody(req);
      const body = JSON.parse(raw) as { id: string; priceMinor: number };
      state.addedProductIds.push(body.id);
      cartSubtotalMinor += body.priceMinor;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ subtotalMinor: cartSubtotalMinor }));
      return;
    }

    if (pathname === '/api/v2/cart/items' && req.method === 'DELETE') {
      state.cartClearCount += 1;
      cartSubtotalMinor = 0;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ cleared: true }));
      return;
    }

    if (pathname === '/api/v2/orders/promo' && req.method === 'POST') {
      state.promoApplyCount += 1;
      const raw = await readBody(req);
      const body = JSON.parse(raw) as { code: string };
      const code = body.code.trim().toUpperCase();

      if (code === 'KUPER500') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: true,
            discount_minor: 50_000,
            currency: 'RUB',
            banner: 'Скидка −500 ₽ применена',
          }),
        );
        return;
      }

      if (code === 'MIN2000') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: false,
            error_message: 'Добавьте товаров на 1 200 ₽ — минимальная сумма заказа 2 000 ₽',
          }),
        );
        return;
      }

      if (code === 'REGIONONLY') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: false,
            error_message: 'Промокод не действует в вашем регионе',
          }),
        );
        return;
      }

      if (code === 'NOSTACK') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(
          JSON.stringify({
            applied: false,
            error_message: 'Промокод не суммируется с текущей акцией',
          }),
        );
        return;
      }

      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(
        JSON.stringify({
          applied: false,
          error_message: 'Срок действия промокода закончился',
        }),
      );
      return;
    }

    if (pathname === '/api/v2/orders/promo' && req.method === 'DELETE') {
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
