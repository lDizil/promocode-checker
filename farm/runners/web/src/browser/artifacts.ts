import type { Page } from 'playwright';
import { redactSecrets, sanitizeUrl } from '../logger.js';
import { FARM_LIMITS, type JobArtifact } from '../types.js';

export interface CaptureArtifactsOptions {
  page: Page;
  traceLines: readonly string[];
  extraSecrets: readonly string[];
  merchantSlug: string;
  platform: string;
  inconclusiveReason?: string;
}

export async function captureScreenshotArtifact(
  page: Page,
  meta: Record<string, unknown>,
): Promise<JobArtifact | null> {
  if (page.isClosed()) {
    return null;
  }

  const currentUrl = sanitizeUrl(page.url());
  const baseMeta = { ...meta, url: currentUrl };

  try {
    const fullPng = await page.screenshot({
      type: 'png',
      fullPage: true,
      timeout: 4000,
    });
    if (fullPng.byteLength <= FARM_LIMITS.TARGET_SCREENSHOT_MAX_BYTES) {
      return {
        kind: 'screenshot',
        content_type: 'image/png',
        data: fullPng,
        meta_json: JSON.stringify({ ...baseMeta, full_page: true }),
      };
    }

    const viewportPng = await page.screenshot({
      type: 'png',
      fullPage: false,
      timeout: 4000,
    });
    if (viewportPng.byteLength <= FARM_LIMITS.TARGET_SCREENSHOT_MAX_BYTES) {
      return {
        kind: 'screenshot',
        content_type: 'image/png',
        data: viewportPng,
        meta_json: JSON.stringify({ ...baseMeta, full_page: false }),
      };
    }

    const viewportJpeg = await page.screenshot({
      type: 'jpeg',
      quality: 75,
      fullPage: false,
      timeout: 4000,
    });
    if (viewportJpeg.byteLength <= FARM_LIMITS.MAX_ARTIFACT_BYTES) {
      return {
        kind: 'screenshot',
        content_type: 'image/jpeg',
        data: viewportJpeg,
        meta_json: JSON.stringify({ ...baseMeta, full_page: false, fallback_jpeg: true }),
      };
    }
    return null;
  } catch {
    return null;
  }
}

export function buildRedactedLogArtifact(
  traceLines: readonly string[],
  extraSecrets: readonly string[],
  meta: Record<string, unknown>,
): JobArtifact | null {
  if (traceLines.length === 0) {
    return null;
  }
  const redacted = traceLines
    .map((line) => redactSecrets(line, extraSecrets))
    .join('\n');
  const maxLogBytes = 256 * 1024;
  let data = Buffer.from(redacted, 'utf8');
  if (data.byteLength > maxLogBytes) {
    data = data.subarray(data.byteLength - maxLogBytes);
  }
  return {
    kind: 'log',
    content_type: 'text/plain; charset=utf-8',
    data,
    meta_json: JSON.stringify(meta),
  };
}

export async function captureInconclusiveArtifacts(
  options: CaptureArtifactsOptions,
): Promise<JobArtifact[]> {
  const artifacts: JobArtifact[] = [];
  const meta = {
    merchant_slug: options.merchantSlug,
    platform: options.platform,
    inconclusive_reason: options.inconclusiveReason ?? 'unknown',
  };

  const screenshot = await captureScreenshotArtifact(options.page, meta);
  if (screenshot) {
    artifacts.push(screenshot);
  }

  const logArtifact = buildRedactedLogArtifact(options.traceLines, options.extraSecrets, meta);
  if (logArtifact) {
    artifacts.push(logArtifact);
  }

  return artifacts.slice(0, FARM_LIMITS.MAX_ARTIFACTS_PER_JOB);
}
