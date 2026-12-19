import fs from 'node:fs';
import path from 'node:path';
import readline from 'node:readline/promises';
import { chromium } from 'playwright';
import { PaymentGuard } from '../browser/paymentGuard.js';
import { PLATFORM_PROFILES } from '../browser/sessionContext.js';
import { REQUIRED_CHROME_ARG } from '../config.js';
import { Logger, redactSecrets, sanitizeUrl } from '../logger.js';
import type { CustomerType, WebPlatform } from '../types.js';

const MERCHANT_URLS: Record<string, string> = {
  'yandex-lavka': 'https://lavka.yandex.ru/',
  kuper: 'https://kuper.ru/',
};

export interface CaptureCliOptions {
  merchant: string;
  label: string;
  platform: WebPlatform;
  customerType: CustomerType;
  region: string;
  notes: string;
  upload: boolean;
  adminUrl: string;
  sessionId?: string;
  outPath?: string;
  startUrl?: string;
  help: boolean;
}

export function parseCaptureArgs(argv: readonly string[], env: NodeJS.ProcessEnv = process.env): CaptureCliOptions {
  const flags = new Map<string, string>();
  let upload = false;
  let help = false;

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i]!;
    if (arg === '--help' || arg === '-h') {
      help = true;
      continue;
    }
    if (arg === '--upload') {
      upload = true;
      continue;
    }
    if (arg.startsWith('--')) {
      const eqIdx = arg.indexOf('=');
      if (eqIdx !== -1) {
        flags.set(arg.slice(2, eqIdx), arg.slice(eqIdx + 1));
      } else {
        const next = argv[i + 1];
        if (next && !next.startsWith('--')) {
          flags.set(arg.slice(2), next);
          i += 1;
        }
      }
    }
  }

  const merchant = (flags.get('merchant') ?? '').trim();
  const label = (flags.get('label') ?? '').trim();
  const platformRaw = (flags.get('platform') ?? 'web').trim();
  const customerTypeRaw = (flags.get('customer-type') ?? 'existing').trim();
  const region = (flags.get('region') ?? 'RU-MOW').trim() || 'RU-MOW';
  const notes = (flags.get('notes') ?? '').trim();
  const adminUrl = (flags.get('admin-url') ?? env.FARM_ADMIN_URL ?? 'http://127.0.0.1:8090')
    .trim()
    .replace(/\/$/, '');
  const sessionId = flags.get('session-id')?.trim() || undefined;
  const outPath = flags.get('out')?.trim() || undefined;
  const startUrl = flags.get('url')?.trim() || undefined;

  if (help) {
    return {
      merchant,
      label,
      platform: 'web',
      customerType: 'existing',
      region,
      notes,
      upload,
      adminUrl,
      sessionId,
      outPath,
      startUrl,
      help: true,
    };
  }

  if (!merchant || !(merchant in MERCHANT_URLS)) {
    throw new Error(
      `--merchant is required and must be one of: ${Object.keys(MERCHANT_URLS).join(', ')}`,
    );
  }
  if (platformRaw !== 'web' && platformRaw !== 'mobile_web') {
    throw new Error(`--platform must be "web" or "mobile_web" (got "${platformRaw}")`);
  }
  if (customerTypeRaw !== 'all' && customerTypeRaw !== 'new' && customerTypeRaw !== 'existing') {
    throw new Error(`--customer-type must be "all", "new", or "existing" (got "${customerTypeRaw}")`);
  }
  if (!label && !sessionId) {
    throw new Error('--label is required (unless rotating an existing session with --session-id)');
  }

  return {
    merchant,
    label: label || `${merchant}-${platformRaw}`,
    platform: platformRaw,
    customerType: customerTypeRaw,
    region,
    notes,
    upload,
    adminUrl,
    sessionId,
    outPath,
    startUrl,
    help: false,
  };
}

function printUsage(): void {
  process.stdout.write(`
Checker Farm Session Capture CLI (ADR-09 compliant)

Usage:
  npm run capture-session -- \\
    --merchant=yandex-lavka|kuper \\
    --label=lavka-main \\
    --platform=web|mobile_web \\
    --customer-type=existing|new|all \\
    --region=RU-MOW \\
    [--notes="Test account without payment cards"] \\
    [--out=./sessions/lavka-main.session.json] \\
    [--upload --admin-url=http://127.0.0.1:8090 [--session-id=<uuid>]]

Environment:
  FARM_ADMIN_TOKEN  Required when --upload is set (never printed to stdout)
  FARM_ADMIN_URL    Optional default for --admin-url (default http://127.0.0.1:8090)
`);
}

async function uploadSessionToControlPlane(
  options: CaptureCliOptions,
  storageState: unknown,
  adminToken: string,
): Promise<{ id: string; status: string }> {
  const isUpdate = Boolean(options.sessionId);
  const endpoint = isUpdate
    ? `${options.adminUrl}/admin/v1/sessions/${encodeURIComponent(options.sessionId!)}`
    : `${options.adminUrl}/admin/v1/sessions`;

  const body = isUpdate
    ? {
        auth_state: storageState,
        status: 'ready',
        reset_cooldown: true,
        ...(options.notes ? { notes: options.notes } : {}),
      }
    : {
        merchant_slug: options.merchant,
        platform: options.platform,
        customer_type: options.customerType,
        region: options.region,
        account_label: options.label,
        auth_state: storageState,
        status: 'ready',
        notes: options.notes || 'Captured via capture-session CLI (no payment cards attached)',
      };

  const response = await fetch(endpoint, {
    method: isUpdate ? 'PATCH' : 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${adminToken}`,
    },
    body: JSON.stringify(body),
  });

  if (!response.ok) {
    const errText = redactSecrets(await response.text().catch(() => ''), [adminToken]);
    throw new Error(
      `Farm Admin API ${isUpdate ? 'PATCH' : 'POST'} ${sanitizeUrl(endpoint)} failed with HTTP ${response.status}: ${errText.slice(0, 200)}`,
    );
  }

  const parsed = (await response.json()) as { id?: string; status?: string };
  return {
    id: String(parsed.id ?? options.sessionId ?? ''),
    status: String(parsed.status ?? 'ready'),
  };
}

async function run(): Promise<void> {
  const options = parseCaptureArgs(process.argv.slice(2), process.env);
  if (options.help) {
    printUsage();
    return;
  }

  const adminToken = (process.env.FARM_ADMIN_TOKEN ?? '').trim();
  if (options.upload && !adminToken) {
    throw new Error('FARM_ADMIN_TOKEN environment variable is required when using --upload');
  }

  const targetUrl = options.startUrl ?? MERCHANT_URLS[options.merchant]!;
  const profile = PLATFORM_PROFILES[options.platform];
  const logger = new Logger({
    level: 'warn',
    component: 'capture-session',
    secrets: adminToken ? [adminToken] : [],
  });

  process.stdout.write(
    [
      '',
      `Opening headed Chromium for ${options.merchant} (${options.platform}) -> ${targetUrl}`,
      'IMPORTANT (ADR-09):',
      '  1. Use a dedicated test account with NO bank cards or SBP payment methods attached.',
      '  2. Complete login, set your delivery address (e.g. Moscow), and verify the cart opens.',
      '  3. Do NOT place any order or bind any payment method (payment routes are blocked).',
      '',
    ].join('\n'),
  );

  const browser = await chromium.launch({
    headless: false,
    args: [REQUIRED_CHROME_ARG],
  });

  try {
    const context = await browser.newContext({
      viewport: profile.viewport,
      userAgent: profile.userAgent,
      isMobile: profile.isMobile,
      hasTouch: profile.hasTouch,
      deviceScaleFactor: profile.deviceScaleFactor,
      locale: profile.locale,
      timezoneId: profile.timezoneId,
    });
    const guard = new PaymentGuard(logger);
    await guard.install(context);

    const page = await context.newPage();
    await page.goto(targetUrl, { waitUntil: 'domcontentloaded' });

    const rl = readline.createInterface({
      input: process.stdin,
      output: process.stdout,
    });
    try {
      await rl.question('Press ENTER here once logged in and delivery address is set...');
    } finally {
      rl.close();
    }

    const storageState = await context.storageState();
    const cookieCount = storageState.cookies.length;
    const originCount = storageState.origins.length;

    if (options.upload) {
      const uploaded = await uploadSessionToControlPlane(options, storageState, adminToken);
      process.stdout.write(
        `Session uploaded cleanly to Farm Control Plane (id=${uploaded.id}, status=${uploaded.status}, cookies=${cookieCount}, origins=${originCount}).\n`,
      );
    }

    if (!options.upload || options.outPath) {
      const safeLabel = options.label.replace(/[^a-zA-Z0-9._-]/g, '_');
      const outputFile = path.resolve(
        options.outPath ?? path.join(process.cwd(), 'sessions', `${options.merchant}-${safeLabel}-${options.platform}.session.json`),
      );
      fs.mkdirSync(path.dirname(outputFile), { recursive: true, mode: 0o700 });
      fs.writeFileSync(outputFile, JSON.stringify(storageState, null, 2), { mode: 0o600 });
      process.stdout.write(
        `Session saved locally to ${outputFile} (mode 0600, cookies=${cookieCount}, origins=${originCount}). Never commit this file!\n`,
      );
    }

    await context.close();
  } finally {
    await browser.close();
  }
}

const isDirectExecution =
  process.argv[1] !== undefined &&
  path.resolve(process.argv[1]).endsWith(path.join('cli', 'captureSession.ts'));

if (isDirectExecution) {
  run().catch((err) => {
    const rawMsg = err instanceof Error ? err.message : String(err);
    const adminToken = (process.env.FARM_ADMIN_TOKEN ?? '').trim();
    const safeMsg = redactSecrets(rawMsg, adminToken ? [adminToken] : []);
    process.stderr.write(`Error: ${safeMsg}\n`);
    process.exitCode = 1;
  });
}
