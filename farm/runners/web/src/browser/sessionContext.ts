import type { Browser, BrowserContext, BrowserContextOptions, Page } from 'playwright';
import type { Logger } from '../logger.js';
import type { WebPlatform } from '../types.js';
import { PaymentGuard } from './paymentGuard.js';

export interface ParsedStorageCookie {
  name: string;
  value: string;
  domain: string;
  path: string;
  expires: number;
  httpOnly: boolean;
  secure: boolean;
  sameSite: 'Strict' | 'Lax' | 'None';
}

export interface ParsedStorageState {
  cookies: ParsedStorageCookie[];
  origins: Array<{
    origin: string;
    localStorage: Array<{ name: string; value: string }>;
  }>;
}

export type StorageStateParseResult =
  | { ok: true; state: ParsedStorageState }
  | { ok: false; error: string };

export interface ProxyConfig {
  server: string;
  username?: string;
  password?: string;
}

export interface PlatformProfile {
  viewport: { width: number; height: number };
  userAgent: string;
  isMobile: boolean;
  hasTouch: boolean;
  deviceScaleFactor?: number;
  locale: string;
  timezoneId: string;
}

export const PLATFORM_PROFILES: Record<WebPlatform, PlatformProfile> = {
  web: {
    viewport: { width: 1366, height: 900 },
    userAgent:
      'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36',
    isMobile: false,
    hasTouch: false,
    locale: 'ru-RU',
    timezoneId: 'Europe/Moscow',
  },
  mobile_web: {
    viewport: { width: 390, height: 844 },
    userAgent:
      'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.6998.135 Mobile Safari/537.36',
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 3,
    locale: 'ru-RU',
    timezoneId: 'Europe/Moscow',
  },
};

const VALID_PROXY_SCHEMES = new Set(['http:', 'https:', 'socks5:']);
const VALID_SAME_SITE = new Set(['Strict', 'Lax', 'None']);
const SENSITIVE_STORAGE_NAME_PATTERN = /(token|auth|session|jwt|key|secret|csrf|sid|uid|bearer)/i;

function normalizeCookie(raw: unknown, idx: number): ParsedStorageCookie | string {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return `cookies[${idx}] must be an object`;
  }
  const c = raw as Record<string, unknown>;
  if (typeof c.name !== 'string' || c.name.trim() === '') {
    return `cookies[${idx}].name must be a non-empty string`;
  }
  if (typeof c.value !== 'string') {
    return `cookies[${idx}].value must be a string`;
  }

  let domain = typeof c.domain === 'string' ? c.domain.trim() : '';
  let cookiePath = typeof c.path === 'string' && c.path.trim() !== '' ? c.path : '/';

  if (!domain) {
    if (typeof c.url === 'string' && c.url.trim() !== '') {
      try {
        const parsedUrl = new URL(c.url.trim());
        domain = parsedUrl.hostname;
        if (typeof c.path !== 'string') {
          cookiePath = parsedUrl.pathname || '/';
        }
      } catch {
        return `cookies[${idx}].url is invalid`;
      }
    } else {
      return `cookies[${idx}] must define a non-empty domain or url`;
    }
  }

  if (c.expires !== undefined && (typeof c.expires !== 'number' || !Number.isFinite(c.expires))) {
    return `cookies[${idx}].expires must be a finite number`;
  }
  if (c.httpOnly !== undefined && typeof c.httpOnly !== 'boolean') {
    return `cookies[${idx}].httpOnly must be a boolean`;
  }
  if (c.secure !== undefined && typeof c.secure !== 'boolean') {
    return `cookies[${idx}].secure must be a boolean`;
  }
  if (c.sameSite !== undefined && (typeof c.sameSite !== 'string' || !VALID_SAME_SITE.has(c.sameSite))) {
    return `cookies[${idx}].sameSite must be Strict, Lax, or None`;
  }

  return {
    name: c.name,
    value: c.value,
    domain,
    path: cookiePath,
    expires: (c.expires as number | undefined) ?? -1,
    httpOnly: (c.httpOnly as boolean | undefined) ?? false,
    secure: (c.secure as boolean | undefined) ?? false,
    sameSite: (c.sameSite as 'Strict' | 'Lax' | 'None' | undefined) ?? 'Lax',
  };
}

function normalizeOrigin(
  raw: unknown,
  idx: number,
): { origin: string; localStorage: Array<{ name: string; value: string }> } | string {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return `origins[${idx}] must be an object`;
  }
  const o = raw as Record<string, unknown>;
  if (typeof o.origin !== 'string' || o.origin.trim() === '') {
    return `origins[${idx}].origin must be a non-empty string`;
  }
  try {
    // Verify origin is a valid URL
    void new URL(o.origin);
  } catch {
    return `origins[${idx}].origin must be a valid URL`;
  }
  if (!Array.isArray(o.localStorage)) {
    return `origins[${idx}].localStorage must be an array`;
  }
  const entries: Array<{ name: string; value: string }> = [];
  for (let j = 0; j < o.localStorage.length; j += 1) {
    const item = o.localStorage[j];
    if (!item || typeof item !== 'object' || Array.isArray(item)) {
      return `origins[${idx}].localStorage[${j}] must be an object`;
    }
    const kv = item as Record<string, unknown>;
    if (typeof kv.name !== 'string' || typeof kv.value !== 'string') {
      return `origins[${idx}].localStorage[${j}] must have string name and value`;
    }
    entries.push({ name: kv.name, value: kv.value });
  }
  return { origin: o.origin, localStorage: entries };
}

export function parseStorageState(rawJson: string): StorageStateParseResult {
  const trimmed = rawJson.trim();
  if (!trimmed) {
    return { ok: false, error: 'auth_state_json is empty' };
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return { ok: false, error: 'auth_state_json is not valid JSON' };
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { ok: false, error: 'auth_state_json must be a JSON object' };
  }
  const obj = parsed as Record<string, unknown>;
  if (!Array.isArray(obj.cookies)) {
    return { ok: false, error: 'auth_state_json missing cookies array' };
  }
  if (obj.origins !== undefined && !Array.isArray(obj.origins)) {
    return { ok: false, error: 'auth_state_json origins must be an array' };
  }

  const cookies: ParsedStorageCookie[] = [];
  for (let i = 0; i < obj.cookies.length; i += 1) {
    const res = normalizeCookie(obj.cookies[i], i);
    if (typeof res === 'string') {
      return { ok: false, error: `auth_state_json invalid: ${res}` };
    }
    cookies.push(res);
  }

  const origins: ParsedStorageState['origins'] = [];
  const rawOrigins = (obj.origins ?? []) as unknown[];
  for (let i = 0; i < rawOrigins.length; i += 1) {
    const res = normalizeOrigin(rawOrigins[i], i);
    if (typeof res === 'string') {
      return { ok: false, error: `auth_state_json invalid: ${res}` };
    }
    origins.push(res);
  }

  return {
    ok: true,
    state: { cookies, origins },
  };
}

export function parseProxyUrl(rawProxyUrl: string): ProxyConfig | undefined {
  const trimmed = rawProxyUrl.trim();
  if (!trimmed) {
    return undefined;
  }
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error('Invalid proxy_url format');
  }
  if (!VALID_PROXY_SCHEMES.has(parsed.protocol)) {
    throw new Error(`Unsupported proxy scheme: ${parsed.protocol}`);
  }
  const config: ProxyConfig = {
    server: `${parsed.protocol}//${parsed.host}`,
  };
  if (parsed.username) {
    config.username = decodeURIComponent(parsed.username);
  }
  if (parsed.password) {
    config.password = decodeURIComponent(parsed.password);
  }
  return config;
}

export function extractProxySecrets(proxy?: ProxyConfig): string[] {
  const secrets: string[] = [];
  if (proxy?.username && proxy.username.length >= 4) {
    secrets.push(proxy.username);
  }
  if (proxy?.password && proxy.password.length >= 4) {
    secrets.push(proxy.password);
  }
  return secrets;
}

export function extractStorageStateSecrets(state: ParsedStorageState): string[] {
  const secrets = new Set<string>();
  const maybeAdd = (name: string, value: string): void => {
    const trimmed = value.trim();
    if (!trimmed) {
      return;
    }
    if (trimmed.length >= 8 || (SENSITIVE_STORAGE_NAME_PATTERN.test(name) && trimmed.length >= 4)) {
      secrets.add(trimmed);
    }
  };

  for (const cookie of state.cookies) {
    maybeAdd(cookie.name, cookie.value);
  }
  for (const origin of state.origins) {
    for (const item of origin.localStorage) {
      maybeAdd(item.name, item.value);
    }
  }
  return Array.from(secrets);
}

export interface SessionBrowserHandle {
  context: BrowserContext;
  page: Page;
  paymentGuard: PaymentGuard;
  close(): Promise<void>;
}

export interface CreateSessionContextOptions {
  browser: Browser;
  platform: WebPlatform;
  storageState: ParsedStorageState;
  proxy?: ProxyConfig;
  logger: Logger;
}

export async function createSessionBrowserContext(
  options: CreateSessionContextOptions,
): Promise<SessionBrowserHandle> {
  const profile = PLATFORM_PROFILES[options.platform];
  const contextOptions: BrowserContextOptions = {
    viewport: profile.viewport,
    userAgent: profile.userAgent,
    isMobile: profile.isMobile,
    hasTouch: profile.hasTouch,
    locale: profile.locale,
    timezoneId: profile.timezoneId,
    storageState: options.storageState,
  };
  if (profile.deviceScaleFactor !== undefined) {
    contextOptions.deviceScaleFactor = profile.deviceScaleFactor;
  }
  if (options.proxy) {
    contextOptions.proxy = options.proxy;
  }

  const context = await options.browser.newContext(contextOptions);
  try {
    const paymentGuard = new PaymentGuard(options.logger);
    // Defense in depth: install payment/order-creation blocker BEFORE any page navigation.
    await paymentGuard.install(context);
    const page = await context.newPage();

    return {
      context,
      page,
      paymentGuard,
      async close(): Promise<void> {
        try {
          await context.close();
        } catch {
          // Ignore double-close or browser shutdown races.
        }
      },
    };
  } catch (err) {
    await context.close().catch(() => {});
    throw err;
  }
}
