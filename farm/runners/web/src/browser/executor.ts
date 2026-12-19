import type { Browser } from 'playwright';
import { parseBasketHint } from '../adapters/detection.js';
import { truncateRawReason } from '../adapters/reasonClassifier.js';
import type { AdapterRegistry } from '../adapters/registry.js';
import type { AdapterOutcome } from '../adapters/types.js';
import type { JobExecutionHandler, JobResultDraft } from '../agent/runnerLoop.js';
import type { AdapterOverridesMap } from '../config.js';
import { type Logger, redactSecrets } from '../logger.js';
import { FARM_LIMITS, type FarmJobLease, type JobArtifact } from '../types.js';
import { buildRedactedLogArtifact, captureScreenshotArtifact } from './artifacts.js';
import {
  createSessionBrowserContext,
  extractProxySecrets,
  extractStorageStateSecrets,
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

function mapAdapterOutcomeToDraft(
  outcome: AdapterOutcome,
  extraSecrets: readonly string[],
): JobResultDraft {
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
      draft.applied_conditions_note = truncateRawReason(
        redactSecrets(outcome.appliedConditionsNote, extraSecrets),
      );
    }
  } else if (outcome.outcome === 'rejected') {
    draft.reject_reason = outcome.rejectReason ?? 'other';
    if (outcome.rawReason) {
      draft.raw_reason = truncateRawReason(redactSecrets(outcome.rawReason, extraSecrets));
    }
  } else {
    draft.inconclusive_reason = outcome.inconclusiveReason ?? 'internal_error';
    if (outcome.rawReason) {
      draft.raw_reason = truncateRawReason(redactSecrets(outcome.rawReason, extraSecrets));
    }
  }
  return draft;
}

function computeBoundedPageTimeoutMs(job: FarmJobLease): { opMs: number; navMs: number } {
  const requestedMs = Math.max(3000, (job.timeout_sec > 0 ? job.timeout_sec : 90) * 1000);
  const leaseRemainingMs =
    job.lease_expires_unix_ms > 0 ? Math.max(3000, job.lease_expires_unix_ms - Date.now() - 4000) : requestedMs;
  const budgetMs = Math.min(requestedMs, leaseRemainingMs);
  return {
    opMs: Math.min(10_000, Math.max(2000, Math.floor(budgetMs * 0.6))),
    navMs: Math.min(15_000, Math.max(3000, Math.floor(budgetMs * 0.75))),
  };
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

    const extraSecrets = [
      ...extractProxySecrets(proxy),
      ...extractStorageStateSecrets(parsedState.state),
    ];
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

    const timeouts = computeBoundedPageTimeoutMs(job);
    handle.page.setDefaultTimeout(timeouts.opMs);
    handle.page.setDefaultNavigationTimeout(timeouts.navMs);

    let preCleanupScreenshot: JobArtifact | null = null;
    const captureDiagnosticScreenshot = async (reason: string): Promise<void> => {
      if (preCleanupScreenshot || handle.page.isClosed()) {
        return;
      }
      preCleanupScreenshot = await captureScreenshotArtifact(handle.page, {
        merchant_slug: job.merchant_slug,
        platform: job.platform,
        inconclusive_reason: reason,
        captured_before_cleanup: true,
      });
    };

    // Unblock any hung Playwright call when the job deadline aborts, while giving
    // responsive adapters a short grace window to run finally cleanup cleanly.
    let abortCloseTimer: NodeJS.Timeout | null = null;
    const onAbort = () => {
      trace('job deadline signal aborted');
      void captureDiagnosticScreenshot('timeout').catch(() => {});
      abortCloseTimer = setTimeout(() => {
        if (!handle.page.isClosed()) {
          void handle.page.close().catch(() => {});
        }
      }, 1500);
      abortCloseTimer.unref?.();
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
          captureDiagnosticScreenshot,
        });
      } catch (err) {
        const timedOut = signal.aborted;
        const safeErrMsg = redactSecrets(
          err instanceof Error ? err.message : 'Adapter execution error',
          extraSecrets,
        );
        trace(`adapter failed: ${safeErrMsg}`);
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
            : truncateRawReason(safeErrMsg),
        };
      }

      if (handle.paymentGuard.blockedCount > 0) {
        trace(`payment guard blocked ${handle.paymentGuard.blockedCount} forbidden request(s)`);
      }

      const draft = mapAdapterOutcomeToDraft(outcome, extraSecrets);
      if (draft.outcome === 'inconclusive') {
        const meta = {
          merchant_slug: job.merchant_slug,
          platform: job.platform,
          inconclusive_reason: draft.inconclusive_reason ?? 'unknown',
        };
        const artifacts: JobArtifact[] = [];
        const screenshot =
          preCleanupScreenshot ?? (await captureScreenshotArtifact(handle.page, meta));
        if (screenshot) {
          artifacts.push(screenshot);
        }
        const logArtifact = buildRedactedLogArtifact(traceLines, extraSecrets, meta);
        if (logArtifact) {
          artifacts.push(logArtifact);
        }
        if (artifacts.length > 0) {
          draft.artifacts = artifacts.slice(0, FARM_LIMITS.MAX_ARTIFACTS_PER_JOB);
        }
      }
      return draft;
    } finally {
      if (abortCloseTimer) {
        clearTimeout(abortCloseTimer);
      }
      signal.removeEventListener('abort', onAbort);
      await handle.close();
    }
  }
}
