import type { Browser } from 'playwright';
import { parseBasketHint } from '../adapters/detection.js';
import { truncateRawReason } from '../adapters/reasonClassifier.js';
import type { AdapterRegistry } from '../adapters/registry.js';
import type { AdapterOutcome } from '../adapters/types.js';
import type { JobExecutionHandler, JobResultDraft } from '../agent/runnerLoop.js';
import type { AdapterOverridesMap } from '../config.js';
import type { Logger } from '../logger.js';
import type { FarmJobLease } from '../types.js';
import { captureInconclusiveArtifacts } from './artifacts.js';
import {
  createSessionBrowserContext,
  extractCookieSecrets,
  extractProxySecrets,
  parseProxyUrl,
  parseStorageState,
  type ProxyConfig,
} from './sessionContext.js';

export interface PlaywrightJobExecutorOptions {
  browser: Browser;
  registry: AdapterRegistry;
  logger: Logger;
  adapterOverrides?: AdapterOverridesMap;
}

function mapAdapterOutcomeToDraft(outcome: AdapterOutcome): JobResultDraft {
  const draft: JobResultDraft = {
    outcome: outcome.outcome,
    session_health: outcome.sessionHealth,
  };
  if (outcome.outcome === 'applied') {
    if (outcome.discountMinor !== undefined) {
      draft.discount_minor = outcome.discountMinor;
    }
    if (outcome.currency) {
      draft.currency = outcome.currency;
    }
    if (outcome.discountPercent !== undefined) {
      draft.discount_percent = outcome.discountPercent;
    }
    if (outcome.appliedConditionsNote) {
      draft.applied_conditions_note = truncateRawReason(outcome.appliedConditionsNote);
    }
  } else if (outcome.outcome === 'rejected') {
    draft.reject_reason = outcome.rejectReason ?? 'other';
    if (outcome.rawReason) {
      draft.raw_reason = truncateRawReason(outcome.rawReason);
    }
  } else {
    draft.inconclusive_reason = outcome.inconclusiveReason ?? 'internal_error';
    if (outcome.rawReason) {
      draft.raw_reason = truncateRawReason(outcome.rawReason);
    }
  }
  return draft;
}

export class PlaywrightJobExecutor implements JobExecutionHandler {
  private readonly browser: Browser;
  private readonly registry: AdapterRegistry;
  private readonly logger: Logger;
  private readonly adapterOverrides: AdapterOverridesMap;

  constructor(options: PlaywrightJobExecutorOptions) {
    this.browser = options.browser;
    this.registry = options.registry;
    this.logger = options.logger.child('executor');
    this.adapterOverrides = options.adapterOverrides ?? {};
  }

  async execute(job: FarmJobLease, signal: AbortSignal): Promise<JobResultDraft> {
    const adapter = this.registry.get(job.merchant_slug);
    if (!adapter) {
      return {
        outcome: 'inconclusive',
        inconclusive_reason: 'internal_error',
        session_health: 'ok',
        raw_reason: `No web adapter registered for merchant "${job.merchant_slug}"`,
      };
    }

    if (!adapter.supportedPlatforms.includes(job.platform)) {
      return {
        outcome: 'inconclusive',
        inconclusive_reason: 'internal_error',
        session_health: 'ok',
        raw_reason: `Adapter "${job.merchant_slug}" does not support platform "${job.platform}"`,
      };
    }

    const parsedState = parseStorageState(job.auth_state_json);
    if (!parsedState.ok) {
      this.logger.warn('job received invalid auth_state_json; flagging session needs_reauth', {
        job_id: job.job_id,
        merchant_slug: job.merchant_slug,
        reason: parsedState.error,
      });
      return {
        outcome: 'inconclusive',
        inconclusive_reason: 'needs_reauth',
        session_health: 'needs_reauth',
        raw_reason: 'Session storageState is empty or malformed',
      };
    }

    let proxy: ProxyConfig | undefined;
    try {
      proxy = parseProxyUrl(job.proxy_url);
    } catch {
      this.logger.warn('job received malformed proxy_url; continuing as internal_error', {
        job_id: job.job_id,
        merchant_slug: job.merchant_slug,
      });
      return {
        outcome: 'inconclusive',
        inconclusive_reason: 'internal_error',
        session_health: 'ok',
        raw_reason: 'Malformed proxy URL on leased job',
      };
    }

    const extraSecrets = [...extractProxySecrets(proxy), ...extractCookieSecrets(parsedState.state)];
    const jobLogger = this.logger.child(job.merchant_slug, extraSecrets);
    const traceLines: string[] = [];
    const trace = (message: string): void => {
      traceLines.push(`${new Date().toISOString()} ${message}`);
    };

    const handle = await createSessionBrowserContext({
      browser: this.browser,
      platform: job.platform,
      storageState: parsedState.state,
      proxy,
      logger: jobLogger,
    });

    const onAbort = () => {
      trace('job deadline signal aborted');
    };
    signal.addEventListener('abort', onAbort, { once: true });

    try {
      const basketHint = parseBasketHint(job.basket_hint_json);
      let outcome: AdapterOutcome;
      try {
        outcome = await adapter.checkPromo({
          page: handle.page,
          merchantSlug: job.merchant_slug,
          code: job.code,
          platform: job.platform,
          customerType: job.customer_type,
          region: job.region,
          basketHint,
          signal,
          logger: jobLogger,
          override: this.adapterOverrides[job.merchant_slug],
          trace,
        });
      } catch (err) {
        const timedOut = signal.aborted;
        trace(`adapter failed: ${err instanceof Error ? err.message : String(err)}`);
        jobLogger.warn('adapter execution threw error', {
          job_id: job.job_id,
          timed_out: timedOut,
          error: err,
        });
        outcome = {
          outcome: 'inconclusive',
          inconclusiveReason: timedOut ? 'timeout' : 'internal_error',
          sessionHealth: 'ok',
          rawReason: timedOut
            ? 'Verification timed out before completing'
            : truncateRawReason(err instanceof Error ? err.message : 'Adapter execution error'),
        };
      }

      if (handle.paymentGuard.blockedCount > 0) {
        trace(`payment guard blocked ${handle.paymentGuard.blockedCount} forbidden request(s)`);
      }

      const draft = mapAdapterOutcomeToDraft(outcome);
      if (draft.outcome === 'inconclusive') {
        const artifacts = await captureInconclusiveArtifacts({
          page: handle.page,
          traceLines,
          extraSecrets,
          merchantSlug: job.merchant_slug,
          platform: job.platform,
          inconclusiveReason: draft.inconclusive_reason,
        });
        if (artifacts.length > 0) {
          draft.artifacts = artifacts;
        }
      }
      return draft;
    } finally {
      signal.removeEventListener('abort', onAbort);
      await handle.close();
    }
  }
}
