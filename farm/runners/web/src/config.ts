import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import type { LogLevel } from './logger.js';
import type { DeviceDescriptor, WebPlatform } from './types.js';

export interface AdapterOverride {
  baseUrl?: string;
  challengeWaitMs?: number;
}

export type AdapterOverridesMap = Record<string, AdapterOverride>;

export interface GrpcTlsConfig {
  enabled: boolean;
  caCertPath?: string;
  clientCertPath?: string;
  clientKeyPath?: string;
}

export interface RunnerConfig {
  grpcAddr: string;
  nodeToken: string;
  tls: GrpcTlsConfig;
  nodeName: string;
  nodeVersion: string;
  webSlots: number;
  platforms: WebPlatform[];
  maxConcurrentBrowsers: number;
  pollIntervalMs: number;
  headless: boolean;
  chromeArgs: string[];
  protoPath: string;
  adapterOverrides: AdapterOverridesMap;
  shutdownTimeoutMs: number;
  logLevel: LogLevel;
}

export const REQUIRED_CHROME_ARG = '--disable-dev-shm-usage';
const DEFAULT_PACKAGE_VERSION = '0.1.0';
const VALID_PLATFORMS = new Set<WebPlatform>(['web', 'mobile_web']);
const VALID_LOG_LEVELS = new Set<LogLevel>(['debug', 'info', 'warn', 'error']);

function parseBoolean(raw: string | undefined, defaultValue: boolean, name: string): boolean {
  if (raw === undefined || raw.trim() === '') {
    return defaultValue;
  }
  const normalized = raw.trim().toLowerCase();
  if (normalized === 'true' || normalized === '1' || normalized === 'yes') {
    return true;
  }
  if (normalized === 'false' || normalized === '0' || normalized === 'no') {
    return false;
  }
  throw new Error(`Invalid boolean for ${name}: ${raw}`);
}

function parseIntInRange(
  raw: string | undefined,
  defaultValue: number,
  min: number,
  max: number,
  name: string,
): number {
  if (raw === undefined || raw.trim() === '') {
    return defaultValue;
  }
  const parsed = Number.parseInt(raw.trim(), 10);
  if (!Number.isInteger(parsed) || String(parsed) !== raw.trim() || parsed < min || parsed > max) {
    throw new Error(`Invalid integer for ${name}: expected ${min}..${max}`);
  }
  return parsed;
}

function parsePlatforms(raw: string | undefined): WebPlatform[] {
  const source = raw === undefined || raw.trim() === '' ? 'web,mobile_web' : raw;
  const result: WebPlatform[] = [];
  for (const part of source.split(',')) {
    const trimmed = part.trim() as WebPlatform;
    if (!trimmed) {
      continue;
    }
    if (!VALID_PLATFORMS.has(trimmed)) {
      throw new Error(
        `Invalid platform in FARM_WEB_PLATFORMS: "${trimmed}" (allowed: web, mobile_web)`,
      );
    }
    if (!result.includes(trimmed)) {
      result.push(trimmed);
    }
  }
  if (result.length === 0) {
    throw new Error('FARM_WEB_PLATFORMS must contain at least one platform (web or mobile_web)');
  }
  return result;
}

function parseChromeArgs(raw: string | undefined): string[] {
  const args: string[] = [];
  if (raw && raw.trim() !== '') {
    for (const token of raw.split(/[\s,]+/)) {
      const trimmed = token.trim();
      if (trimmed && !args.includes(trimmed)) {
        args.push(trimmed);
      }
    }
  }
  if (!args.includes(REQUIRED_CHROME_ARG)) {
    args.push(REQUIRED_CHROME_ARG);
  }
  return args;
}

function parseAdapterOverrides(raw: string | undefined): AdapterOverridesMap {
  if (!raw || raw.trim() === '') {
    return {};
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch (err) {
    throw new Error(
      `Invalid JSON in FARM_ADAPTER_OVERRIDES_JSON: ${err instanceof Error ? err.message : String(err)}`,
    );
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('FARM_ADAPTER_OVERRIDES_JSON must be a JSON object mapping merchant slug to overrides');
  }
  const result: AdapterOverridesMap = {};
  for (const [slug, value] of Object.entries(parsed as Record<string, unknown>)) {
    if (!value || typeof value !== 'object' || Array.isArray(value)) {
      throw new Error(`Invalid override object for merchant "${slug}"`);
    }
    const obj = value as Record<string, unknown>;
    const override: AdapterOverride = {};
    if (obj.baseUrl !== undefined) {
      if (typeof obj.baseUrl !== 'string' || obj.baseUrl.trim() === '') {
        throw new Error(`Invalid baseUrl override for merchant "${slug}"`);
      }
      // Validate URL format without leaking secrets
      const url = new URL(obj.baseUrl.trim());
      override.baseUrl = url.toString().replace(/\/$/, '');
    }
    if (obj.challengeWaitMs !== undefined) {
      if (
        typeof obj.challengeWaitMs !== 'number' ||
        !Number.isFinite(obj.challengeWaitMs) ||
        obj.challengeWaitMs < 0
      ) {
        throw new Error(`Invalid challengeWaitMs override for merchant "${slug}"`);
      }
      override.challengeWaitMs = obj.challengeWaitMs;
    }
    result[slug] = override;
  }
  return result;
}

export function resolveDefaultProtoPath(): string {
  const currentDir = path.dirname(fileURLToPath(import.meta.url));
  const candidates = [
    path.resolve(currentDir, '../../../proto/farm/v1/runner.proto'),
    path.resolve(currentDir, '../../../../proto/farm/v1/runner.proto'),
    '/app/proto/farm/v1/runner.proto',
    path.resolve(process.cwd(), '../../proto/farm/v1/runner.proto'),
  ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  return candidates[0]!;
}

export function loadConfig(env: NodeJS.ProcessEnv = process.env): RunnerConfig {
  const grpcAddr = (env.FARM_GRPC_ADDR ?? '127.0.0.1:9090').trim();
  if (!grpcAddr) {
    throw new Error('FARM_GRPC_ADDR must not be empty');
  }

  const nodeToken = (env.FARM_NODE_TOKEN ?? '').trim();
  if (!nodeToken) {
    throw new Error('FARM_NODE_TOKEN is required');
  }

  const tlsEnabled = parseBoolean(env.FARM_GRPC_TLS_ENABLED, false, 'FARM_GRPC_TLS_ENABLED');
  const caCertPath = env.FARM_GRPC_CA_CERT_PATH?.trim() || undefined;
  const clientCertPath = env.FARM_GRPC_CLIENT_CERT_PATH?.trim() || undefined;
  const clientKeyPath = env.FARM_GRPC_CLIENT_KEY_PATH?.trim() || undefined;

  if (Boolean(clientCertPath) !== Boolean(clientKeyPath)) {
    throw new Error(
      'FARM_GRPC_CLIENT_CERT_PATH and FARM_GRPC_CLIENT_KEY_PATH must both be set for mTLS',
    );
  }
  if ((caCertPath || clientCertPath) && !tlsEnabled) {
    throw new Error('TLS certificate paths provided while FARM_GRPC_TLS_ENABLED is false');
  }

  const nodeName = (env.FARM_NODE_NAME ?? `web-runner-${os.hostname()}`).trim();
  if (!nodeName || nodeName.length > 128) {
    throw new Error('FARM_NODE_NAME must be between 1 and 128 characters');
  }

  const nodeVersion = (env.FARM_NODE_VERSION ?? DEFAULT_PACKAGE_VERSION).trim() || DEFAULT_PACKAGE_VERSION;
  const webSlots = parseIntInRange(env.FARM_WEB_SLOTS, 1, 1, 32, 'FARM_WEB_SLOTS');
  const platforms = parsePlatforms(env.FARM_WEB_PLATFORMS);
  const maxConcurrentBrowsers = parseIntInRange(
    env.FARM_MAX_CONCURRENT_BROWSERS,
    1,
    1,
    16,
    'FARM_MAX_CONCURRENT_BROWSERS',
  );
  const pollIntervalMs = parseIntInRange(env.FARM_POLL_INTERVAL_MS, 2000, 100, 60_000, 'FARM_POLL_INTERVAL_MS');
  const headless = parseBoolean(env.FARM_HEADLESS, true, 'FARM_HEADLESS');
  const chromeArgs = parseChromeArgs(env.FARM_CHROME_ARGS);
  const protoPath = env.FARM_PROTO_PATH?.trim() || resolveDefaultProtoPath();
  const adapterOverrides = parseAdapterOverrides(env.FARM_ADAPTER_OVERRIDES_JSON);
  const shutdownTimeoutMs = parseIntInRange(
    env.FARM_SHUTDOWN_TIMEOUT_MS,
    15_000,
    1000,
    120_000,
    'FARM_SHUTDOWN_TIMEOUT_MS',
  );

  const logLevelRaw = (env.FARM_LOG_LEVEL ?? 'info').trim().toLowerCase() as LogLevel;
  if (!VALID_LOG_LEVELS.has(logLevelRaw)) {
    throw new Error(`Invalid FARM_LOG_LEVEL: "${logLevelRaw}"`);
  }

  return {
    grpcAddr,
    nodeToken,
    tls: {
      enabled: tlsEnabled,
      caCertPath,
      clientCertPath,
      clientKeyPath,
    },
    nodeName,
    nodeVersion,
    webSlots,
    platforms,
    maxConcurrentBrowsers,
    pollIntervalMs,
    headless,
    chromeArgs,
    protoPath,
    adapterOverrides,
    shutdownTimeoutMs,
    logLevel: logLevelRaw,
  };
}

export function buildDeviceDescriptors(
  webSlots: number,
  platforms: readonly WebPlatform[],
): DeviceDescriptor[] {
  const osVersion = `node-${process.version}/${os.platform()}-${os.arch()}`;
  const descriptors: DeviceDescriptor[] = [];
  for (let i = 1; i <= webSlots; i += 1) {
    for (const platform of platforms) {
      const prefix = platform === 'mobile_web' ? 'mobile-web' : 'web';
      descriptors.push({
        external_id: `${prefix}-${i}`,
        platform,
        is_physical: false,
        os_version: osVersion,
        installed_apps: [],
      });
    }
  }
  return descriptors;
}
