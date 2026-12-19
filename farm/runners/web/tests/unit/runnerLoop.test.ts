import type * as grpc from '@grpc/grpc-js';
import { describe, expect, it } from 'vitest';
import type { FarmControlClient, HeartbeatStream, RegisterNodeInput } from '../../src/agent/grpcClient.js';
import { type JobExecutionHandler, RunnerLoop } from '../../src/agent/runnerLoop.js';
import { buildDeviceDescriptors } from '../../src/config.js';
import { Logger } from '../../src/logger.js';
import type {
  DeviceHeartbeat,
  FarmJobLease,
  HeartbeatResponse,
  LeaseJobResponse,
  ReportResultRequest,
} from '../../src/types.js';

class FakeHeartbeatStream implements HeartbeatStream {
  sent: Array<{ nodeId: string; devices: DeviceHeartbeat[] }> = [];
  ended = false;
  cancelled = false;
  private dataHandler?: (res: HeartbeatResponse) => void;
  private errorHandler?: (err: grpc.ServiceError) => void;
  private endHandler?: () => void;

  send(nodeId: string, devices: DeviceHeartbeat[]): boolean {
    this.sent.push({ nodeId, devices });
    return true;
  }
  end(): void {
    this.ended = true;
  }
  cancel(): void {
    this.cancelled = true;
  }
  onData(handler: (res: HeartbeatResponse) => void): void {
    this.dataHandler = handler;
  }
  onError(handler: (err: grpc.ServiceError) => void): void {
    this.errorHandler = handler;
  }
  onEnd(handler: () => void): void {
    this.endHandler = handler;
  }
  emitData(res: HeartbeatResponse): void {
    this.dataHandler?.(res);
  }
  emitError(err: grpc.ServiceError): void {
    this.errorHandler?.(err);
  }
  emitEnd(): void {
    this.endHandler?.();
  }
}

class FakeControlClient implements FarmControlClient {
  registerCalls: RegisterNodeInput[] = [];
  leaseCalls: Array<{ nodeId: string; availableSlots: string[] }> = [];
  reportCalls: ReportResultRequest[] = [];
  streams: FakeHeartbeatStream[] = [];
  queuedJobs: FarmJobLease[] = [];

  async registerNode(input: RegisterNodeInput) {
    this.registerCalls.push(input);
    return {
      node_id: '11111111-1111-4111-8111-111111111111',
      status: 'online' as const,
      heartbeat_interval_sec: 1,
      devices: input.devices.map((d, idx) => ({
        device_id: `22222222-2222-4222-8222-22222222222${idx}`,
        external_id: d.external_id,
        rotation_status: 'active' as const,
      })),
    };
  }

  openHeartbeat(): HeartbeatStream {
    const stream = new FakeHeartbeatStream();
    this.streams.push(stream);
    return stream;
  }

  async leaseJob(nodeId: string, availableSlots: string[]): Promise<LeaseJobResponse> {
    this.leaseCalls.push({ nodeId, availableSlots: [...availableSlots] });
    const next = this.queuedJobs.shift();
    if (!next) {
      return { has_job: false };
    }
    return { has_job: true, job: next };
  }

  async reportResult(req: ReportResultRequest) {
    this.reportCalls.push(req);
    return { accepted: true, job_status: 'completed' };
  }

  close(): void {
    // no-op
  }
}

function makeJob(overrides: Partial<FarmJobLease> = {}): FarmJobLease {
  return {
    job_id: '33333333-3333-4333-8333-333333333333',
    merchant_slug: 'yandex-lavka',
    code: 'TEST100',
    platform: 'web',
    customer_type: 'existing',
    region: 'RU-MOW',
    basket_hint_json: '{}',
    timeout_sec: 30,
    session_id: '44444444-4444-4444-8444-444444444444',
    auth_state_json: '{"cookies":[],"origins":[]}',
    proxy_url: '',
    device_external_id: 'web-1',
    lease_expires_unix_ms: Date.now() + 45_000,
    ...overrides,
  };
}

async function waitUntil(predicate: () => boolean, timeoutMs = 3000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) {
      return;
    }
    await new Promise((r) => setTimeout(r, 20));
  }
  throw new Error('Condition timed out');
}

describe('RunnerLoop', () => {
  it('enforces maxConcurrentBrowsers=1 semaphore across web-1 and mobile-web-1 slots', async () => {
    const client = new FakeControlClient();
    client.queuedJobs.push(
      makeJob({ job_id: '33333333-3333-4333-8333-333333333331', device_external_id: 'web-1' }),
      makeJob({
        job_id: '33333333-3333-4333-8333-333333333332',
        platform: 'mobile_web',
        device_external_id: 'mobile-web-1',
      }),
    );

    let maxObservedConcurrency = 0;
    let currentConcurrency = 0;
    let releaseFirstJob!: () => void;
    const firstJobGate = new Promise<void>((resolve) => {
      releaseFirstJob = resolve;
    });

    const executor: JobExecutionHandler = {
      async execute(job) {
        currentConcurrency += 1;
        maxObservedConcurrency = Math.max(maxObservedConcurrency, currentConcurrency);
        if (job.job_id.endsWith('1')) {
          await firstJobGate;
        }
        currentConcurrency -= 1;
        return {
          outcome: 'applied',
          discount_minor: 15_000,
          currency: 'RUB',
          session_health: 'ok',
        };
      },
    };

    const loop = new RunnerLoop({
      client,
      executor,
      logger: new Logger({ level: 'error', sink: () => {} }),
      nodeName: 'test-web-node',
      nodeVersion: '0.1.0',
      devices: buildDeviceDescriptors(1, ['web', 'mobile_web']),
      maxConcurrentBrowsers: 1,
      pollIntervalMs: 50,
      shutdownTimeoutMs: 2000,
      initialBackoffMs: 20,
    });

    const runPromise = loop.start();

    await waitUntil(() => currentConcurrency === 1);
    // Give several poll ticks while job #1 is active: LeaseJob must NOT be called a second time.
    await new Promise((r) => setTimeout(r, 180));
    expect(client.leaseCalls).toHaveLength(1);
    expect(client.leaseCalls[0]?.availableSlots).toEqual(['web-1', 'mobile-web-1']);
    expect(maxObservedConcurrency).toBe(1);

    // Release job #1 -> job #2 should now lease and complete.
    releaseFirstJob();
    await waitUntil(() => client.reportCalls.length === 2);

    await loop.stop();
    await runPromise;

    expect(maxObservedConcurrency).toBe(1);
    expect(client.reportCalls.map((r) => r.job_id)).toEqual([
      '33333333-3333-4333-8333-333333333331',
      '33333333-3333-4333-8333-333333333332',
    ]);
  });

  it('stops leasing on draining node_status and excludes drained/disabled device slots', async () => {
    const client = new FakeControlClient();
    const executor: JobExecutionHandler = {
      async execute() {
        return { outcome: 'applied', session_health: 'ok' };
      },
    };

    const loop = new RunnerLoop({
      client,
      executor,
      logger: new Logger({ level: 'error', sink: () => {} }),
      nodeName: 'drain-test-node',
      nodeVersion: '0.1.0',
      devices: buildDeviceDescriptors(1, ['web', 'mobile_web']),
      maxConcurrentBrowsers: 1,
      pollIntervalMs: 40,
      shutdownTimeoutMs: 2000,
    });

    const runPromise = loop.start();
    await waitUntil(() => client.streams.length === 1 && client.leaseCalls.length >= 1);

    // Disable mobile-web-1 only: subsequent LeaseJob calls must only advertise web-1.
    client.streams[0]!.emitData({
      node_status: 'online',
      directives: [{ external_id: 'mobile-web-1', rotation_status: 'disabled' }],
      server_unix_ms: Date.now(),
    });

    const leaseCountBefore = client.leaseCalls.length;
    await waitUntil(() => client.leaseCalls.length > leaseCountBefore);
    expect(client.leaseCalls.at(-1)?.availableSlots).toEqual(['web-1']);

    // Switch entire node to draining: no further LeaseJob calls must occur.
    client.streams[0]!.emitData({
      node_status: 'draining',
      directives: [],
      server_unix_ms: Date.now(),
    });
    const callsAtDrain = client.leaseCalls.length;
    await new Promise((r) => setTimeout(r, 150));
    expect(client.leaseCalls.length).toBe(callsAtDrain);

    await loop.stop();
    await runPromise;
  });

  it('reports inconclusive/internal_error when executor throws unexpectedly', async () => {
    const client = new FakeControlClient();
    client.queuedJobs.push(makeJob());

    const executor: JobExecutionHandler = {
      async execute() {
        throw new Error('simulated crash inside browser');
      },
    };

    const loop = new RunnerLoop({
      client,
      executor,
      logger: new Logger({ level: 'error', sink: () => {} }),
      nodeName: 'crash-guard-node',
      nodeVersion: '0.1.0',
      devices: buildDeviceDescriptors(1, ['web']),
      maxConcurrentBrowsers: 1,
      pollIntervalMs: 40,
      shutdownTimeoutMs: 2000,
    });

    const runPromise = loop.start();
    await waitUntil(() => client.reportCalls.length === 1);
    await loop.stop();
    await runPromise;

    expect(client.reportCalls[0]).toMatchObject({
      outcome: 'inconclusive',
      inconclusive_reason: 'internal_error',
      session_health: 'ok',
    });
  });

  it('ignores stale heartbeat stream errors so replacement stream timers stay intact', async () => {
    const client = new FakeControlClient();
    const executor: JobExecutionHandler = {
      async execute() {
        return { outcome: 'applied', session_health: 'ok' };
      },
    };

    const loop = new RunnerLoop({
      client,
      executor,
      logger: new Logger({ level: 'error', sink: () => {} }),
      nodeName: 'stale-hb-node',
      nodeVersion: '0.1.0',
      devices: buildDeviceDescriptors(1, ['web']),
      maxConcurrentBrowsers: 1,
      pollIntervalMs: 100,
      shutdownTimeoutMs: 2000,
      initialBackoffMs: 20,
    });

    const runPromise = loop.start();
    await waitUntil(() => client.streams.length === 1);
    const stream1 = client.streams[0]!;

    // Trigger disconnect on stream1 -> reconnect opens stream2.
    const fakeErr = Object.assign(new Error('stream broken'), { code: 14 }) as grpc.ServiceError;
    stream1.emitError(fakeErr);
    await waitUntil(() => client.streams.length === 2);
    const stream2 = client.streams[1]!;

    // Now emit late stale error/end on superseded stream1: must NOT disturb stream2 or open stream3.
    stream1.emitError(fakeErr);
    stream1.emitEnd();

    const sentBefore = stream2.sent.length;
    await waitUntil(() => stream2.sent.length > sentBefore, 2000);
    expect(client.streams).toHaveLength(2);

    await loop.stop();
    await runPromise;
  });

  it('stop() waits for an in-flight leaseJob to register, execute, and report its result', async () => {
    const client = new FakeControlClient();
    let releaseLease!: () => void;
    let leaseStarted!: () => void;
    const leaseStartedPromise = new Promise<void>((resolve) => {
      leaseStarted = resolve;
    });
    const leaseGate = new Promise<void>((resolve) => {
      releaseLease = resolve;
    });

    const originalLease = client.leaseJob.bind(client);
    client.leaseJob = async (nodeId, slots) => {
      leaseStarted();
      await leaseGate;
      return originalLease(nodeId, slots);
    };
    client.queuedJobs.push(makeJob({ job_id: '77777777-7777-4777-8777-777777777777' }));

    const executor: JobExecutionHandler = {
      async execute() {
        await new Promise((r) => setTimeout(r, 80));
        return {
          outcome: 'applied',
          discount_minor: 25_000,
          currency: 'RUB',
          session_health: 'ok',
        };
      },
    };

    const loop = new RunnerLoop({
      client,
      executor,
      logger: new Logger({ level: 'error', sink: () => {} }),
      nodeName: 'inflight-stop-node',
      nodeVersion: '0.1.0',
      devices: buildDeviceDescriptors(1, ['web']),
      maxConcurrentBrowsers: 1,
      pollIntervalMs: 40,
      shutdownTimeoutMs: 5000,
    });

    const runPromise = loop.start();
    await leaseStartedPromise;

    // Request graceful stop WHILE leaseJob RPC is still in flight.
    const stopPromise = loop.stop();
    // Now Control Plane finishes returning the leased job.
    releaseLease();

    await stopPromise;
    await runPromise;

    expect(client.reportCalls).toHaveLength(1);
    expect(client.reportCalls[0]).toMatchObject({
      job_id: '77777777-7777-4777-8777-777777777777',
      outcome: 'applied',
      discount_minor: 25_000,
    });
  });
});
