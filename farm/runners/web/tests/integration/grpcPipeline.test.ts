import * as grpc from '@grpc/grpc-js';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { type Browser, chromium } from 'playwright';
import { createDefaultAdapterRegistry } from '../../src/adapters/registry.js';
import { FarmGrpcClient, NODE_AUTH_HEADER } from '../../src/agent/grpcClient.js';
import { loadFarmRunnerService } from '../../src/agent/proto.js';
import { RunnerLoop } from '../../src/agent/runnerLoop.js';
import { PlaywrightJobExecutor } from '../../src/browser/executor.js';
import {
  buildDeviceDescriptors,
  REQUIRED_CHROME_ARG,
  resolveDefaultProtoPath,
} from '../../src/config.js';
import { Logger } from '../../src/logger.js';
import {
  type LavkaFixtureServer,
  startYandexLavkaFixtureServer,
} from '../fixtures/yandexLavkaServer.js';

interface RecordedReport {
  node_id?: string;
  job_id?: string;
  outcome?: string;
  discount_minor?: number;
  currency?: string;
  discount_percent?: number;
  applied_conditions_note?: string;
  reject_reason?: string;
  raw_reason?: string;
  inconclusive_reason?: string;
  session_health?: string;
  artifacts?: Array<{
    kind?: string;
    content_type?: string;
    data?: Buffer;
    meta_json?: string;
  }>;
}

const VALID_TOKEN = 'integration-test-node-token-0123456789abcdef';
const NODE_UUID = '11111111-2222-4333-8444-555555555555';

function assertToken(metadata: grpc.Metadata): grpc.ServiceError | null {
  const vals = metadata.get(NODE_AUTH_HEADER);
  if (vals.length !== 1 || String(vals[0]) !== VALID_TOKEN) {
    const err = new Error('invalid node token') as grpc.ServiceError;
    err.code = grpc.status.UNAUTHENTICATED;
    return err;
  }
  return null;
}

async function waitUntil(predicate: () => boolean, timeoutMs = 15_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) {
      return;
    }
    await new Promise((r) => setTimeout(r, 50));
  }
  throw new Error('Integration wait timed out');
}

describe('gRPC Pipeline Integration (runner.proto + RunnerLoop + Playwright)', () => {
  const protoPath = resolveDefaultProtoPath();
  let server: grpc.Server;
  let grpcAddr: string;
  let browser: Browser;
  let lavkaFixture: LavkaFixtureServer;

  const registeredRequests: Array<Record<string, unknown>> = [];
  const heartbeatFrames: Array<Record<string, unknown>> = [];
  const reportedResults: RecordedReport[] = [];
  const pendingJobs: Array<Record<string, unknown>> = [];

  beforeAll(async () => {
    lavkaFixture = await startYandexLavkaFixtureServer();
    browser = await chromium.launch({ headless: true, args: [REQUIRED_CHROME_ARG] });

    const ServiceCtor = loadFarmRunnerService(protoPath);
    server = new grpc.Server();

    server.addService(ServiceCtor.service, {
      RegisterNode(
        call: grpc.ServerUnaryCall<Record<string, unknown>, Record<string, unknown>>,
        callback: grpc.sendUnaryData<Record<string, unknown>>,
      ) {
        const authErr = assertToken(call.metadata);
        if (authErr) {
          callback(authErr, null);
          return;
        }
        registeredRequests.push(call.request);
        const rawDevices = Array.isArray(call.request.devices) ? call.request.devices : [];
        callback(null, {
          node_id: NODE_UUID,
          status: 'online',
          heartbeat_interval_sec: 2,
          devices: rawDevices.map((d: Record<string, unknown>, idx: number) => ({
            device_id: `aaaaaaaa-bbbb-4ccc-8ddd-00000000000${idx}`,
            external_id: d.external_id,
            rotation_status: 'active',
          })),
        });
      },

      Heartbeat(call: grpc.ServerDuplexStream<Record<string, unknown>, Record<string, unknown>>) {
        const authErr = assertToken(call.metadata);
        if (authErr) {
          call.emit('error', authErr);
          return;
        }
        call.on('data', (frame: Record<string, unknown>) => {
          heartbeatFrames.push(frame);
          call.write({
            node_status: 'online',
            directives: [],
            server_unix_ms: Date.now(),
          });
        });
        call.on('end', () => {
          call.end();
        });
      },

      LeaseJob(
        call: grpc.ServerUnaryCall<Record<string, unknown>, Record<string, unknown>>,
        callback: grpc.sendUnaryData<Record<string, unknown>>,
      ) {
        const authErr = assertToken(call.metadata);
        if (authErr) {
          callback(authErr, null);
          return;
        }
        const nextJob = pendingJobs.shift();
        if (!nextJob) {
          callback(null, { has_job: false });
          return;
        }
        if (nextJob._triggerCaptcha) {
          lavkaFixture.reset({ mode: 'smartcaptcha' });
        } else {
          lavkaFixture.reset({ mode: 'normal', preloadedSubtotalMinor: 40_000 });
        }
        const { _triggerCaptcha: _, ...wireJob } = nextJob;
        callback(null, { has_job: true, job: wireJob });
      },

      ReportResult(
        call: grpc.ServerUnaryCall<Record<string, unknown>, Record<string, unknown>>,
        callback: grpc.sendUnaryData<Record<string, unknown>>,
      ) {
        const authErr = assertToken(call.metadata);
        if (authErr) {
          callback(authErr, null);
          return;
        }
        reportedResults.push(call.request as RecordedReport);
        callback(null, { accepted: true, job_status: 'completed' });
      },
    });

    const port = await new Promise<number>((resolve, reject) => {
      server.bindAsync('127.0.0.1:0', grpc.ServerCredentials.createInsecure(), (err, boundPort) => {
        if (err) {
          reject(err);
          return;
        }
        resolve(boundPort);
      });
    });
    grpcAddr = `127.0.0.1:${port}`;
  });

  afterAll(async () => {
    await new Promise<void>((resolve) => {
      server.tryShutdown(() => resolve());
    });
    await browser.close();
    await lavkaFixture.close();
  });

  it('rejects requests with invalid x-farm-node-token', async () => {
    const badClient = new FarmGrpcClient({
      grpcAddr,
      nodeToken: 'wrong-token',
      protoPath,
      tls: { enabled: false },
    });

    try {
      await expect(
        badClient.registerNode({
          name: 'bad-node',
          nodeType: 'web',
          version: '0.1.0',
          devices: buildDeviceDescriptors(1, ['web']),
        }),
      ).rejects.toMatchObject({ code: grpc.status.UNAUTHENTICATED });
    } finally {
      badClient.close();
    }
  });

  it('completes full RegisterNode -> Heartbeat -> LeaseJob -> Playwright -> ReportResult flow', async () => {
    const authStateJson = JSON.stringify({
      cookies: [
        {
          name: 'lavka_session',
          value: 'valid',
          domain: '127.0.0.1',
          path: '/',
          expires: -1,
          httpOnly: true,
          secure: false,
          sameSite: 'Lax',
        },
        {
          name: 'Session_id',
          value: 'never_leak_this_cookie_secret_1234',
          domain: '127.0.0.1',
          path: '/',
          expires: -1,
          httpOnly: true,
          secure: false,
          sameSite: 'Lax',
        },
      ],
      origins: [],
    });

    pendingJobs.push(
      {
        job_id: '99999999-1111-4111-8111-111111111111',
        merchant_slug: 'yandex-lavka',
        code: 'SAVE300',
        platform: 'web',
        customer_type: 'existing',
        region: 'RU-MOW',
        basket_hint_json: JSON.stringify({ min_order_minor: 30_000 }),
        timeout_sec: 30,
        session_id: '88888888-1111-4111-8111-111111111111',
        auth_state_json: authStateJson,
        proxy_url: '',
        device_external_id: 'web-1',
        lease_expires_unix_ms: Date.now() + 60_000,
      },
      {
        _triggerCaptcha: true,
        job_id: '99999999-2222-4222-8222-222222222222',
        merchant_slug: 'yandex-lavka',
        code: 'SAVE300',
        platform: 'mobile_web',
        customer_type: 'existing',
        region: 'RU-MOW',
        basket_hint_json: '{}',
        timeout_sec: 30,
        session_id: '88888888-2222-4222-8222-222222222222',
        auth_state_json: authStateJson,
        proxy_url: '',
        device_external_id: 'mobile-web-1',
        lease_expires_unix_ms: Date.now() + 60_000,
      },
    );

    const logger = new Logger({ level: 'error', secrets: [VALID_TOKEN], sink: () => {} });
    const client = new FarmGrpcClient({
      grpcAddr,
      nodeToken: VALID_TOKEN,
      protoPath,
      tls: { enabled: false },
    });
    const executor = new PlaywrightJobExecutor({
      browser,
      registry: createDefaultAdapterRegistry(),
      logger,
      adapterOverrides: {
        'yandex-lavka': { baseUrl: lavkaFixture.url },
      },
    });
    const loop = new RunnerLoop({
      client,
      executor,
      logger,
      nodeName: 'integration-web-runner',
      nodeVersion: '0.1.0',
      devices: buildDeviceDescriptors(1, ['web', 'mobile_web']),
      maxConcurrentBrowsers: 1,
      pollIntervalMs: 100,
      shutdownTimeoutMs: 5000,
    });

    const runPromise = loop.start();
    try {
      await waitUntil(() => reportedResults.length === 2);
    } finally {
      await loop.stop();
      await runPromise;
      client.close();
    }

    expect(registeredRequests).toHaveLength(1);
    expect(heartbeatFrames.length).toBeGreaterThanOrEqual(2);

    const appliedReport = reportedResults.find(
      (r) => r.job_id === '99999999-1111-4111-8111-111111111111',
    );
    expect(appliedReport).toBeDefined();
    expect(appliedReport?.node_id).toBe(NODE_UUID);
    expect(appliedReport?.outcome).toBe('applied');
    expect(appliedReport?.discount_minor).toBe(30_000);
    expect(appliedReport?.currency).toBe('RUB');
    expect(appliedReport?.session_health).toBe('ok');
    expect(appliedReport?.discount_percent).toBeUndefined();

    const captchaReport = reportedResults.find(
      (r) => r.job_id === '99999999-2222-4222-8222-222222222222',
    );
    expect(captchaReport).toBeDefined();
    expect(captchaReport?.outcome).toBe('inconclusive');
    expect(captchaReport?.inconclusive_reason).toBe('captcha');
    expect(captchaReport?.session_health).toBe('captcha');
    expect(captchaReport?.discount_minor).toBeUndefined();

    const screenshot = captchaReport?.artifacts?.find((a) => a.kind === 'screenshot');
    expect(screenshot).toBeDefined();
    expect(screenshot?.content_type).toBe('image/png');
    expect(screenshot?.data?.subarray(0, 4).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47]))).toBe(true);

    const logArtifact = captchaReport?.artifacts?.find((a) => a.kind === 'log');
    expect(logArtifact).toBeDefined();
    expect(logArtifact?.data?.toString('utf8')).not.toContain('never_leak_this_cookie_secret_1234');
  });
});
