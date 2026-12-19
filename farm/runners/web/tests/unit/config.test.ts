import { describe, expect, it } from 'vitest';
import { GRPC_CHANNEL_OPTIONS } from '../../src/agent/grpcClient.js';
import { parseCaptureArgs } from '../../src/cli/captureSession.js';
import { buildDeviceDescriptors, loadConfig, REQUIRED_CHROME_ARG } from '../../src/config.js';

describe('loadConfig', () => {
  it('applies safe defaults and always includes --disable-dev-shm-usage', () => {
    const cfg = loadConfig({ FARM_NODE_TOKEN: 'super-secret-node-token-1234567890' });

    expect(cfg.grpcAddr).toBe('127.0.0.1:9090');
    expect(cfg.webSlots).toBe(1);
    expect(cfg.platforms).toEqual(['web', 'mobile_web']);
    expect(cfg.maxConcurrentBrowsers).toBe(1);
    expect(cfg.pollIntervalMs).toBe(2000);
    expect(cfg.headless).toBe(true);
    expect(cfg.chromeArgs).toContain(REQUIRED_CHROME_ARG);
    expect(cfg.tls.enabled).toBe(false);
    expect(cfg.adapterOverrides).toEqual({});
  });

  it('requires FARM_NODE_TOKEN', () => {
    expect(() => loadConfig({})).toThrow(/FARM_NODE_TOKEN/);
  });

  it('parses custom platforms, slots, chrome args, and adapter overrides', () => {
    const cfg = loadConfig({
      FARM_NODE_TOKEN: 'token-123456',
      FARM_WEB_SLOTS: '2',
      FARM_WEB_PLATFORMS: 'mobile_web, web, mobile_web',
      FARM_MAX_CONCURRENT_BROWSERS: '2',
      FARM_CHROME_ARGS: '--no-sandbox,--disable-gpu',
      FARM_HEADLESS: 'false',
      FARM_ADAPTER_OVERRIDES_JSON: JSON.stringify({
        'yandex-lavka': { baseUrl: 'http://127.0.0.1:4100/' },
        kuper: { baseUrl: 'http://127.0.0.1:4200', challengeWaitMs: 300 },
      }),
    });

    expect(cfg.webSlots).toBe(2);
    expect(cfg.platforms).toEqual(['mobile_web', 'web']);
    expect(cfg.maxConcurrentBrowsers).toBe(2);
    expect(cfg.headless).toBe(false);
    expect(cfg.chromeArgs).toEqual(['--no-sandbox', '--disable-gpu', REQUIRED_CHROME_ARG]);
    expect(cfg.adapterOverrides).toEqual({
      'yandex-lavka': { baseUrl: 'http://127.0.0.1:4100' },
      kuper: { baseUrl: 'http://127.0.0.1:4200', challengeWaitMs: 300 },
    });
  });

  it('rejects invalid platforms and partial mTLS config', () => {
    expect(() =>
      loadConfig({
        FARM_NODE_TOKEN: 'token-123456',
        FARM_WEB_PLATFORMS: 'app',
      }),
    ).toThrow(/Invalid platform/);

    expect(() =>
      loadConfig({
        FARM_NODE_TOKEN: 'token-123456',
        FARM_GRPC_TLS_ENABLED: 'true',
        FARM_GRPC_CLIENT_CERT_PATH: '/tmp/client.crt',
      }),
    ).toThrow(/mTLS/);

    expect(() =>
      loadConfig({
        FARM_NODE_TOKEN: 'token-123456',
        FARM_GRPC_TLS_ENABLED: 'false',
        FARM_GRPC_CA_CERT_PATH: '/tmp/ca.crt',
      }),
    ).toThrow(/FARM_GRPC_TLS_ENABLED/);
  });

  it('builds deterministic device descriptors per slot and platform', () => {
    const devices = buildDeviceDescriptors(1, ['web', 'mobile_web']);
    expect(devices.map((d) => ({ id: d.external_id, platform: d.platform, phys: d.is_physical }))).toEqual([
      { id: 'web-1', platform: 'web', phys: false },
      { id: 'mobile-web-1', platform: 'mobile_web', phys: false },
    ]);
  });
});

describe('parseCaptureArgs', () => {
  it('parses upload flags and defaults cleanly', () => {
    const parsed = parseCaptureArgs([
      '--merchant=yandex-lavka',
      '--label=lavka-main',
      '--platform=mobile_web',
      '--customer-type=existing',
      '--region=RU-MOW',
      '--upload',
      '--admin-url=http://127.0.0.1:8081/',
    ]);

    expect(parsed).toMatchObject({
      merchant: 'yandex-lavka',
      label: 'lavka-main',
      platform: 'mobile_web',
      customerType: 'existing',
      region: 'RU-MOW',
      upload: true,
      adminUrl: 'http://127.0.0.1:8081',
      help: false,
    });
  });

  it('rejects unsupported merchants', () => {
    expect(() => parseCaptureArgs(['--merchant=ozon', '--label=test'])).toThrow(/yandex-lavka/);
  });
});

describe('GRPC_CHANNEL_OPTIONS', () => {
  it('stays compatible with Go gRPC server default KeepaliveEnforcementPolicy', () => {
    expect(GRPC_CHANNEL_OPTIONS['grpc.keepalive_permit_without_calls']).toBe(0);
    expect(Number(GRPC_CHANNEL_OPTIONS['grpc.keepalive_time_ms'])).toBeGreaterThanOrEqual(300_000);
  });
});
