import { status as grpcStatus } from '@grpc/grpc-js';
import type { Logger } from '../logger.js';
import type {
  DeviceDescriptor,
  DeviceHeartbeat,
  FarmJobLease,
  NodeStatus,
  ReportResultRequest,
  RotationStatus,
  SlotStatus,
} from '../types.js';
import type { FarmControlClient, HeartbeatStream } from './grpcClient.js';
import { BrowserSemaphore } from './semaphore.js';

export type JobResultDraft = Omit<ReportResultRequest, 'node_id' | 'job_id'>;

export interface JobExecutionHandler {
  execute(job: FarmJobLease, signal: AbortSignal): Promise<JobResultDraft>;
}

export interface RunnerLoopOptions {
  client: FarmControlClient;
  executor: JobExecutionHandler;
  logger: Logger;
  nodeName: string;
  nodeVersion: string;
  devices: DeviceDescriptor[];
  maxConcurrentBrowsers: number;
  pollIntervalMs: number;
  shutdownTimeoutMs: number;
  metadata?: Record<string, string>;
  initialBackoffMs?: number;
  maxBackoffMs?: number;
}

interface SlotState {
  descriptor: DeviceDescriptor;
  rotationStatus: RotationStatus;
  busy: boolean;
}

const DEFAULT_INITIAL_BACKOFF_MS = 1000;
const DEFAULT_MAX_BACKOFF_MS = 15_000;
const LEASE_SAFETY_MARGIN_MS = 2000;
const MIN_EFFECTIVE_TIMEOUT_MS = 3000;
const REPORT_MAX_ATTEMPTS = 3;

function isTransientGrpcError(err: unknown): boolean {
  const code = (err as { code?: number } | undefined)?.code;
  return (
    code === grpcStatus.UNAVAILABLE ||
    code === grpcStatus.DEADLINE_EXCEEDED ||
    code === grpcStatus.RESOURCE_EXHAUSTED ||
    code === grpcStatus.ABORTED ||
    code === grpcStatus.UNKNOWN
  );
}

function isNotFoundGrpcError(err: unknown): boolean {
  const code = (err as { code?: number } | undefined)?.code;
  return code === grpcStatus.NOT_FOUND;
}

export class RunnerLoop {
  private readonly client: FarmControlClient;
  private readonly executor: JobExecutionHandler;
  private readonly logger: Logger;
  private readonly nodeName: string;
  private readonly nodeVersion: string;
  private readonly metadata: Record<string, string>;
  private readonly slots: Map<string, SlotState>;
  private readonly semaphore: BrowserSemaphore;
  private readonly pollIntervalMs: number;
  private readonly shutdownTimeoutMs: number;
  private readonly initialBackoffMs: number;
  private readonly maxBackoffMs: number;

  private nodeId: string | null = null;
  private nodeStatus: NodeStatus = 'offline';
  private heartbeatIntervalMs = 15_000;
  private clockOffsetMs = 0;

  private heartbeatStream: HeartbeatStream | null = null;
  private heartbeatTimer: NodeJS.Timeout | null = null;
  private heartbeatReconnectTimer: NodeJS.Timeout | null = null;
  private heartbeatReconnectAttempt = 0;

  private running = false;
  private stopping = false;
  private loopPromise: Promise<void> | null = null;
  private pollWakeResolve: (() => void) | null = null;
  private readonly activeJobs = new Set<Promise<void>>();

  constructor(options: RunnerLoopOptions) {
    this.client = options.client;
    this.executor = options.executor;
    this.logger = options.logger.child('runner-loop');
    this.nodeName = options.nodeName;
    this.nodeVersion = options.nodeVersion;
    this.metadata = options.metadata ?? {};
    this.pollIntervalMs = options.pollIntervalMs;
    this.shutdownTimeoutMs = options.shutdownTimeoutMs;
    this.initialBackoffMs = options.initialBackoffMs ?? DEFAULT_INITIAL_BACKOFF_MS;
    this.maxBackoffMs = options.maxBackoffMs ?? DEFAULT_MAX_BACKOFF_MS;
    this.semaphore = new BrowserSemaphore(options.maxConcurrentBrowsers);

    this.slots = new Map();
    for (const descriptor of options.devices) {
      this.slots.set(descriptor.external_id, {
        descriptor,
        rotationStatus: 'active',
        busy: false,
      });
    }
  }

  get currentNodeId(): string | null {
    return this.nodeId;
  }

  get currentNodeStatus(): NodeStatus {
    return this.nodeStatus;
  }

  get activeJobCount(): number {
    return this.activeJobs.size;
  }

  getSlotStates(): Array<{ externalId: string; rotationStatus: RotationStatus; slotStatus: SlotStatus }> {
    return Array.from(this.slots.values()).map((s) => ({
      externalId: s.descriptor.external_id,
      rotationStatus: s.rotationStatus,
      slotStatus: this.stopping ? 'offline' : s.busy ? 'busy' : 'idle',
    }));
  }

  start(): Promise<void> {
    if (this.running) {
      return this.loopPromise ?? Promise.resolve();
    }
    this.running = true;
    this.stopping = false;
    this.loopPromise = this.runMainLoop();
    return this.loopPromise;
  }

  async stop(): Promise<void> {
    if (this.stopping) {
      if (this.loopPromise) {
        await this.loopPromise;
      }
      return;
    }
    this.stopping = true;
    this.logger.info('graceful shutdown requested', {
      active_jobs: this.activeJobs.size,
      shutdown_timeout_ms: this.shutdownTimeoutMs,
    });

    const shutdownDeadline = Date.now() + this.shutdownTimeoutMs;
    this.wakePoll();

    // Wait for the main poll loop FIRST so any in-flight LeaseJob finishes and registers
    // its leased job in activeJobs before we drain active jobs.
    if (this.loopPromise) {
      const remainingForLoop = Math.max(0, shutdownDeadline - Date.now());
      await Promise.race([this.loopPromise, this.delay(remainingForLoop)]);
    }

    if (this.activeJobs.size > 0) {
      const remainingForJobs = Math.max(0, shutdownDeadline - Date.now());
      await Promise.race([
        Promise.allSettled(Array.from(this.activeJobs)),
        this.delay(remainingForJobs),
      ]);
      if (this.activeJobs.size > 0) {
        this.logger.warn('shutdown timeout reached with active jobs still finishing', {
          remaining_jobs: this.activeJobs.size,
        });
      }
    }

    this.clearHeartbeatTimers();

    // Best-effort offline heartbeat before closing the stream.
    if (this.nodeId && this.heartbeatStream) {
      try {
        this.heartbeatStream.send(
          this.nodeId,
          Array.from(this.slots.values()).map((s) => ({
            external_id: s.descriptor.external_id,
            slot_status: 'offline' as const,
          })),
        );
      } catch {
        // Ignore send errors during shutdown.
      }
      try {
        this.heartbeatStream.end();
      } catch {
        // Ignore stream close errors during shutdown.
      }
      this.heartbeatStream = null;
    }

    this.running = false;
  }

  private async runMainLoop(): Promise<void> {
    await this.registerWithBackoff();
    if (this.stopping || !this.nodeId) {
      return;
    }

    this.openHeartbeatStream();

    while (!this.stopping) {
      try {
        const leased = await this.pollOnce();
        if (leased && !this.stopping && this.semaphore.available > 0) {
          // Immediately check if another slot can lease when concurrency > 1.
          continue;
        }
      } catch (err) {
        this.logger.warn('lease poll iteration failed', { error: err });
        if (isNotFoundGrpcError(err) && !this.stopping) {
          this.logger.warn('node registration lost on control plane; re-registering');
          this.closeHeartbeatStream();
          await this.registerWithBackoff();
          if (!this.stopping && this.nodeId) {
            this.openHeartbeatStream();
          }
          continue;
        }
      }
      await this.sleepOrWake(this.pollIntervalMs);
    }
  }

  private async registerWithBackoff(): Promise<void> {
    let attempt = 0;
    while (!this.stopping) {
      try {
        const res = await this.client.registerNode({
          name: this.nodeName,
          nodeType: 'web',
          version: this.nodeVersion,
          metadata: this.metadata,
          devices: Array.from(this.slots.values()).map((s) => s.descriptor),
        });
        this.nodeId = res.node_id;
        this.nodeStatus = res.status;
        this.heartbeatIntervalMs = Math.max(1000, res.heartbeat_interval_sec * 1000);
        for (const registered of res.devices) {
          const slot = this.slots.get(registered.external_id);
          if (slot) {
            slot.rotationStatus = registered.rotation_status;
          }
        }
        this.logger.info('registered web runner node', {
          node_id: this.nodeId,
          node_name: this.nodeName,
          status: this.nodeStatus,
          heartbeat_interval_sec: res.heartbeat_interval_sec,
          slots: this.getSlotStates(),
        });
        return;
      } catch (err) {
        const delayMs = this.computeBackoffMs(attempt);
        attempt += 1;
        this.logger.warn('RegisterNode failed; retrying with backoff', {
          attempt,
          delay_ms: delayMs,
          error: err,
        });
        await this.sleepOrWake(delayMs);
      }
    }
  }

  private openHeartbeatStream(): void {
    if (this.stopping || !this.nodeId) {
      return;
    }
    this.closeHeartbeatStream();

    const stream = this.client.openHeartbeat();
    this.heartbeatStream = stream;

    stream.onData((res) => {
      this.heartbeatReconnectAttempt = 0;
      const prevStatus = this.nodeStatus;
      this.nodeStatus = res.node_status;
      if (res.server_unix_ms > 0) {
        this.clockOffsetMs = res.server_unix_ms - Date.now();
      }
      for (const dir of res.directives) {
        const slot = this.slots.get(dir.external_id);
        if (slot && slot.rotationStatus !== dir.rotation_status) {
          this.logger.info('updated device rotation directive', {
            external_id: dir.external_id,
            prev: slot.rotationStatus,
            next: dir.rotation_status,
          });
          slot.rotationStatus = dir.rotation_status;
        }
      }
      if (prevStatus !== this.nodeStatus) {
        this.logger.info('updated node status directive', {
          prev: prevStatus,
          next: this.nodeStatus,
        });
        if (this.nodeStatus === 'online') {
          this.wakePoll();
        }
      }
    });

    stream.onError((err) => {
      if (this.stopping || this.heartbeatStream !== stream) {
        return;
      }
      this.logger.warn('heartbeat stream error', { error: err });
      this.heartbeatStream = null;
      this.clearHeartbeatTimers();
      if (isNotFoundGrpcError(err)) {
        void this.reregisterAndRestartHeartbeat();
      } else {
        this.scheduleHeartbeatReconnect();
      }
    });

    stream.onEnd(() => {
      if (this.stopping || this.heartbeatStream !== stream) {
        return;
      }
      this.logger.warn('heartbeat stream ended by server; scheduling reconnect');
      this.heartbeatStream = null;
      this.clearHeartbeatTimers();
      this.scheduleHeartbeatReconnect();
    });

    this.sendHeartbeatNow();
    this.heartbeatTimer = setInterval(() => {
      this.sendHeartbeatNow();
    }, this.heartbeatIntervalMs);
    this.heartbeatTimer.unref?.();
  }

  private async reregisterAndRestartHeartbeat(): Promise<void> {
    if (this.stopping) {
      return;
    }
    await this.registerWithBackoff();
    if (!this.stopping && this.nodeId) {
      this.openHeartbeatStream();
    }
  }

  private scheduleHeartbeatReconnect(): void {
    if (this.stopping || this.heartbeatReconnectTimer) {
      return;
    }
    const delayMs = this.computeBackoffMs(this.heartbeatReconnectAttempt);
    this.heartbeatReconnectAttempt += 1;
    this.heartbeatReconnectTimer = setTimeout(() => {
      this.heartbeatReconnectTimer = null;
      this.openHeartbeatStream();
    }, delayMs);
    this.heartbeatReconnectTimer.unref?.();
  }

  private sendHeartbeatNow(): void {
    if (this.stopping || !this.nodeId || !this.heartbeatStream) {
      return;
    }
    const devices: DeviceHeartbeat[] = Array.from(this.slots.values()).map((s) => ({
      external_id: s.descriptor.external_id,
      slot_status: s.busy ? 'busy' : 'idle',
    }));
    try {
      this.heartbeatStream.send(this.nodeId, devices);
    } catch (err) {
      this.logger.warn('failed to write heartbeat frame', { error: err });
    }
  }

  private closeHeartbeatStream(): void {
    this.clearHeartbeatTimers();
    if (this.heartbeatStream) {
      try {
        this.heartbeatStream.cancel();
      } catch {
        // Ignore cancel errors.
      }
      this.heartbeatStream = null;
    }
  }

  private clearHeartbeatTimers(): void {
    if (this.heartbeatTimer) {
      clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = null;
    }
    if (this.heartbeatReconnectTimer) {
      clearTimeout(this.heartbeatReconnectTimer);
      this.heartbeatReconnectTimer = null;
    }
  }

  private computeAvailableSlots(): string[] {
    const eligible: string[] = [];
    for (const slot of this.slots.values()) {
      if (slot.rotationStatus === 'active' && !slot.busy) {
        eligible.push(slot.descriptor.external_id);
      }
    }
    return eligible;
  }

  private async pollOnce(): Promise<boolean> {
    if (this.stopping || !this.nodeId || this.nodeStatus !== 'online') {
      return false;
    }
    if (!this.semaphore.tryAcquire()) {
      return false;
    }

    const availableSlots = this.computeAvailableSlots();
    if (availableSlots.length === 0) {
      this.semaphore.release();
      return false;
    }

    let leaseRes;
    try {
      leaseRes = await this.client.leaseJob(this.nodeId, availableSlots);
    } catch (err) {
      this.semaphore.release();
      throw err;
    }

    if (!leaseRes.has_job || !leaseRes.job) {
      this.semaphore.release();
      return false;
    }

    const job = leaseRes.job;
    const slot = this.slots.get(job.device_external_id);
    if (slot) {
      slot.busy = true;
    }
    this.sendHeartbeatNow();

    const task = this.executeAndReportJob(job, slot).finally(() => {
      if (slot) {
        slot.busy = false;
      }
      this.semaphore.release();
      this.activeJobs.delete(task);
      this.sendHeartbeatNow();
      this.wakePoll();
    });
    this.activeJobs.add(task);
    return true;
  }

  private computeEffectiveTimeoutMs(job: FarmJobLease): number {
    const requestedMs = Math.max(MIN_EFFECTIVE_TIMEOUT_MS, job.timeout_sec * 1000);
    if (job.lease_expires_unix_ms <= 0) {
      return requestedMs;
    }
    const estimatedNow = Date.now() + this.clockOffsetMs;
    const remainingMs = job.lease_expires_unix_ms - estimatedNow - LEASE_SAFETY_MARGIN_MS;
    if (remainingMs <= MIN_EFFECTIVE_TIMEOUT_MS) {
      return Math.min(requestedMs, MIN_EFFECTIVE_TIMEOUT_MS);
    }
    return Math.min(requestedMs, remainingMs);
  }

  private async executeAndReportJob(job: FarmJobLease, slot?: SlotState): Promise<void> {
    const nodeId = this.nodeId;
    if (!nodeId) {
      return;
    }
    const effectiveTimeoutMs = this.computeEffectiveTimeoutMs(job);
    const controller = new AbortController();
    const timeoutHandle = setTimeout(() => {
      controller.abort(new Error(`job timeout after ${effectiveTimeoutMs}ms`));
    }, effectiveTimeoutMs);
    timeoutHandle.unref?.();

    this.logger.info('leased verification job', {
      job_id: job.job_id,
      merchant_slug: job.merchant_slug,
      platform: job.platform,
      region: job.region,
      slot: slot?.descriptor.external_id ?? job.device_external_id,
      timeout_ms: effectiveTimeoutMs,
    });

    let result: JobResultDraft;
    try {
      result = await this.executor.execute(job, controller.signal);
    } catch (err) {
      const timedOut = controller.signal.aborted;
      this.logger.error('job executor threw unexpectedly', {
        job_id: job.job_id,
        merchant_slug: job.merchant_slug,
        timed_out: timedOut,
        error: err,
      });
      result = {
        outcome: 'inconclusive',
        inconclusive_reason: timedOut ? 'timeout' : 'internal_error',
        session_health: 'ok',
        raw_reason: timedOut ? 'Job execution timed out' : 'Internal runner execution error',
      };
    } finally {
      clearTimeout(timeoutHandle);
    }

    const reportReq: ReportResultRequest = {
      node_id: nodeId,
      job_id: job.job_id,
      ...result,
    };

    await this.reportWithRetry(reportReq);
  }

  private async reportWithRetry(req: ReportResultRequest): Promise<void> {
    for (let attempt = 1; attempt <= REPORT_MAX_ATTEMPTS; attempt += 1) {
      try {
        const res = await this.client.reportResult(req);
        this.logger.info('reported job result', {
          job_id: req.job_id,
          outcome: req.outcome,
          reject_reason: req.reject_reason,
          inconclusive_reason: req.inconclusive_reason,
          session_health: req.session_health,
          artifacts_count: req.artifacts?.length ?? 0,
          accepted: res.accepted,
          job_status: res.job_status,
        });
        return;
      } catch (err) {
        const retryable = isTransientGrpcError(err) && attempt < REPORT_MAX_ATTEMPTS;
        this.logger.warn('ReportResult RPC failed', {
          job_id: req.job_id,
          attempt,
          retryable,
          error: err,
        });
        if (!retryable) {
          return;
        }
        await this.delay(attempt * 500);
      }
    }
  }

  private computeBackoffMs(attempt: number): number {
    const exp = this.initialBackoffMs * Math.pow(2, Math.min(attempt, 6));
    return Math.min(exp, this.maxBackoffMs);
  }

  private sleepOrWake(ms: number): Promise<void> {
    if (this.stopping) {
      return Promise.resolve();
    }
    return new Promise((resolve) => {
      const timer = setTimeout(() => {
        this.pollWakeResolve = null;
        resolve();
      }, ms);
      timer.unref?.();
      this.pollWakeResolve = () => {
        clearTimeout(timer);
        this.pollWakeResolve = null;
        resolve();
      };
    });
  }

  private wakePoll(): void {
    if (this.pollWakeResolve) {
      this.pollWakeResolve();
    }
  }

  private delay(ms: number): Promise<void> {
    return new Promise((resolve) => {
      const timer = setTimeout(resolve, ms);
      timer.unref?.();
    });
  }
}
