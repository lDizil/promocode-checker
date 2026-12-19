import type { Page } from 'playwright';
import type { AdapterOverride } from '../config.js';
import type { Logger } from '../logger.js';
import type {
  CustomerType,
  InconclusiveReason,
  Outcome,
  RejectReason,
  SessionHealth,
  WebPlatform,
} from '../types.js';

export interface BasketHint {
  minOrderMinor?: number;
  category?: string;
  retailer?: string;
}

export interface AdapterContext {
  page: Page;
  merchantSlug: string;
  code: string;
  platform: WebPlatform;
  customerType: CustomerType;
  region: string;
  basketHint: BasketHint;
  signal: AbortSignal;
  logger: Logger;
  override?: AdapterOverride;
  trace(message: string): void;
  captureDiagnosticScreenshot(reason: string): Promise<void>;
}

export interface AdapterOutcome {
  outcome: Outcome;
  sessionHealth: SessionHealth;
  discountMinor?: number;
  currency?: string;
  discountPercent?: number;
  appliedConditionsNote?: string;
  rejectReason?: RejectReason;
  rawReason?: string;
  inconclusiveReason?: InconclusiveReason;
}

export interface MerchantAdapter {
  readonly merchantSlug: string;
  readonly supportedPlatforms: readonly WebPlatform[];
  checkPromo(ctx: AdapterContext): Promise<AdapterOutcome>;
}
