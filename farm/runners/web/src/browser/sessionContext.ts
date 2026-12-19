import type { Browser, BrowserContext, BrowserContextOptions, Page } from 'playwright';
import type { Logger } from '../logger.js';
import type { WebPlatform } from '../types.js';
import { PaymentGuard } from './paymentGuard.js';

export interface ParsedStorageState {
  cookies: Array<{
    name: string;
    value: string;
    domain: string;
    path: string;
    expires: number;
    httpOnly: boolean;
    secure: boolean;
    sameSite: 'Strict' | 'Lax' | 'None';
  }>;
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
  return {
    ok: true,
    state: {
      cookies: obj.cookies as ParsedStorageState['cookies'],
      origins: (obj.origins ?? []) as ParsedStorageState['origins'],
    },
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

export function extractCookieSecrets(state: ParsedStorageState): string[] {
  const secrets: string[] = [];
  for (const cookie of state.cookies) {
    if (typeof cookie.value === 'string' && cookie.value.length >= 8) {
      secrets.push(cookie.value);
    }
  }
  return secrets;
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
}
