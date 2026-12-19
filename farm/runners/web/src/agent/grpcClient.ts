import fs from 'node:fs';
import * as grpc from '@grpc/grpc-js';
import type { GrpcTlsConfig } from '../config.js';
import type {
  CustomerType,
  DeviceDescriptor,
  DeviceDirective,
  DeviceHeartbeat,
  FarmJobLease,
  HeartbeatResponse,
  LeaseJobResponse,
  NodeStatus,
  RegisteredDevice,
  RegisterNodeResponse,
  ReportResultRequest,
  ReportResultResponse,
  RotationStatus,
  WebPlatform,
} from '../types.js';
import { type FarmRunnerGrpcClient, loadFarmRunnerService } from './proto.js';

export const NODE_AUTH_HEADER = 'x-farm-node-token';
const MAX_GRPC_MSG_BYTES = 32 * 1024 * 1024;
const DEFAULT_UNARY_DEADLINE_MS = 15_000;

// Keepalive settings compatible with Go gRPC server default KeepaliveEnforcementPolicy
// (MinTime: 5m, PermitWithoutStream: false). Liveness is maintained by the Heartbeat stream.
export const GRPC_CHANNEL_OPTIONS: grpc.ClientOptions = {
  'grpc.max_receive_message_length': MAX_GRPC_MSG_BYTES,
  'grpc.max_send_message_length': MAX_GRPC_MSG_BYTES,
  'grpc.keepalive_time_ms': 360_000,
  'grpc.keepalive_timeout_ms': 20_000,
  'grpc.keepalive_permit_without_calls': 0,
};

export interface RegisterNodeInput {
  name: string;
  nodeType: 'web';
  version: string;
  metadata?: Record<string, string>;
  devices: DeviceDescriptor[];
}

export interface HeartbeatStream {
  send(nodeId: string, devices: DeviceHeartbeat[]): boolean;
  end(): void;
  cancel(): void;
  onData(handler: (res: HeartbeatResponse) => void): void;
  onError(handler: (err: grpc.ServiceError) => void): void;
  onEnd(handler: () => void): void;
}

export interface FarmControlClient {
  registerNode(input: RegisterNodeInput, timeoutMs?: number): Promise<RegisterNodeResponse>;
  openHeartbeat(): HeartbeatStream;
  leaseJob(nodeId: string, availableSlots: string[], timeoutMs?: number): Promise<LeaseJobResponse>;
  reportResult(req: ReportResultRequest, timeoutMs?: number): Promise<ReportResultResponse>;
  close(): void;
}

export interface FarmGrpcClientOptions {
  grpcAddr: string;
  nodeToken: string;
  protoPath: string;
  tls: GrpcTlsConfig;
}

function buildCredentials(tls: GrpcTlsConfig): grpc.ChannelCredentials {
  if (!tls.enabled) {
    return grpc.credentials.createInsecure();
  }
  const rootCerts = tls.caCertPath ? fs.readFileSync(tls.caCertPath) : null;
  const privateKey = tls.clientKeyPath ? fs.readFileSync(tls.clientKeyPath) : null;
  const certChain = tls.clientCertPath ? fs.readFileSync(tls.clientCertPath) : null;
  return grpc.credentials.createSsl(rootCerts, privateKey, certChain);
}

function parseNodeStatus(raw: unknown): NodeStatus {
  if (raw === 'draining' || raw === 'offline') {
    return raw;
  }
  return 'online';
}

function parseRotationStatus(raw: unknown): RotationStatus {
  if (raw === 'draining' || raw === 'disabled') {
    return raw;
  }
  return 'active';
}

function parseWebPlatform(raw: unknown): WebPlatform {
  return raw === 'mobile_web' ? 'mobile_web' : 'web';
}

function parseCustomerType(raw: unknown): CustomerType {
  if (raw === 'new' || raw === 'existing') {
    return raw;
  }
  return 'all';
}

function decodeRegisterResponse(raw: Record<string, unknown>): RegisterNodeResponse {
  const rawDevices = Array.isArray(raw.devices) ? raw.devices : [];
  const devices: RegisteredDevice[] = rawDevices.map((d) => {
    const item = (d ?? {}) as Record<string, unknown>;
    return {
      device_id: String(item.device_id ?? ''),
      external_id: String(item.external_id ?? ''),
      rotation_status: parseRotationStatus(item.rotation_status),
    };
  });
  const intervalRaw = Number(raw.heartbeat_interval_sec ?? 15);
  return {
    node_id: String(raw.node_id ?? ''),
    status: parseNodeStatus(raw.status),
    heartbeat_interval_sec: Number.isFinite(intervalRaw) && intervalRaw > 0 ? intervalRaw : 15,
    devices,
  };
}

function decodeHeartbeatResponse(raw: Record<string, unknown>): HeartbeatResponse {
  const rawDirectives = Array.isArray(raw.directives) ? raw.directives : [];
  const directives: DeviceDirective[] = rawDirectives.map((d) => {
    const item = (d ?? {}) as Record<string, unknown>;
    return {
      external_id: String(item.external_id ?? ''),
      rotation_status: parseRotationStatus(item.rotation_status),
    };
  });
  return {
    node_status: parseNodeStatus(raw.node_status),
    directives,
    server_unix_ms: Number(raw.server_unix_ms ?? 0),
  };
}

function decodeLeaseJobResponse(raw: Record<string, unknown>): LeaseJobResponse {
  const hasJob = Boolean(raw.has_job);
  if (!hasJob || !raw.job || typeof raw.job !== 'object') {
    return { has_job: false };
  }
  const j = raw.job as Record<string, unknown>;
  const timeoutRaw = Number(j.timeout_sec ?? 90);
  const job: FarmJobLease = {
    job_id: String(j.job_id ?? ''),
    merchant_slug: String(j.merchant_slug ?? ''),
    code: String(j.code ?? ''),
    platform: parseWebPlatform(j.platform),
    customer_type: parseCustomerType(j.customer_type),
    region: String(j.region ?? 'RU-MOW'),
    basket_hint_json: String(j.basket_hint_json ?? ''),
    timeout_sec: Number.isFinite(timeoutRaw) && timeoutRaw > 0 ? timeoutRaw : 90,
    session_id: String(j.session_id ?? ''),
    auth_state_json: String(j.auth_state_json ?? ''),
    proxy_url: String(j.proxy_url ?? ''),
    device_external_id: String(j.device_external_id ?? ''),
    lease_expires_unix_ms: Number(j.lease_expires_unix_ms ?? 0),
  };
  return { has_job: true, job };
}

export function encodeReportResultPayload(req: ReportResultRequest): Record<string, unknown> {
  const payload: Record<string, unknown> = {
    node_id: req.node_id,
    job_id: req.job_id,
    outcome: req.outcome,
    session_health: req.session_health,
  };
  if (req.discount_minor !== undefined) {
    payload.discount_minor = Math.round(req.discount_minor);
  }
  if (req.currency !== undefined && req.currency !== '') {
    payload.currency = req.currency;
  }
  if (req.discount_percent !== undefined) {
    payload.discount_percent = req.discount_percent;
  }
  if (req.applied_conditions_note !== undefined && req.applied_conditions_note !== '') {
    payload.applied_conditions_note = req.applied_conditions_note;
  }
  if (req.reject_reason !== undefined) {
    payload.reject_reason = req.reject_reason;
  }
  if (req.raw_reason !== undefined && req.raw_reason !== '') {
    payload.raw_reason = req.raw_reason;
  }
  if (req.inconclusive_reason !== undefined) {
    payload.inconclusive_reason = req.inconclusive_reason;
  }
  if (req.artifacts && req.artifacts.length > 0) {
    payload.artifacts = req.artifacts.map((art) => ({
      kind: art.kind,
      content_type: art.content_type,
      data: art.data,
      meta_json: art.meta_json,
    }));
  }
  return payload;
}

export function encodeDeviceHeartbeats(devices: DeviceHeartbeat[]): Record<string, unknown>[] {
  return devices.map((d) => {
    const item: Record<string, unknown> = {
      external_id: d.external_id,
      slot_status: d.slot_status,
    };
    if (d.battery_pct !== undefined) {
      item.battery_pct = d.battery_pct;
    }
    if (d.temp_c !== undefined) {
      item.temp_c = d.temp_c;
    }
    return item;
  });
}

export class FarmGrpcClient implements FarmControlClient {
  private readonly client: FarmRunnerGrpcClient;
  private readonly nodeToken: string;

  constructor(options: FarmGrpcClientOptions) {
    const ServiceCtor = loadFarmRunnerService(options.protoPath);
    const creds = buildCredentials(options.tls);
    this.nodeToken = options.nodeToken;
    this.client = new ServiceCtor(options.grpcAddr, creds, GRPC_CHANNEL_OPTIONS);
  }

  private authMetadata(): grpc.Metadata {
    const md = new grpc.Metadata();
    md.set(NODE_AUTH_HEADER, this.nodeToken);
    return md;
  }

  private callOptions(timeoutMs = DEFAULT_UNARY_DEADLINE_MS): grpc.CallOptions {
    return { deadline: new Date(Date.now() + timeoutMs) };
  }

  registerNode(input: RegisterNodeInput, timeoutMs?: number): Promise<RegisterNodeResponse> {
    const req = {
      node_info: {
        name: input.name,
        node_type: input.nodeType,
        version: input.version,
        metadata: input.metadata ?? {},
      },
      devices: input.devices,
    };
    return new Promise((resolve, reject) => {
      this.client.RegisterNode(req, this.authMetadata(), this.callOptions(timeoutMs), (err, res) => {
        if (err) {
          reject(err);
          return;
        }
        resolve(decodeRegisterResponse(res ?? {}));
      });
    });
  }

  openHeartbeat(): HeartbeatStream {
    const stream = this.client.Heartbeat(this.authMetadata());
    return {
      send(nodeId: string, devices: DeviceHeartbeat[]): boolean {
        if (stream.writableEnded || stream.destroyed) {
          return false;
        }
        return stream.write({
          node_id: nodeId,
          devices: encodeDeviceHeartbeats(devices),
        });
      },
      end(): void {
        if (!stream.writableEnded) {
          stream.end();
        }
      },
      cancel(): void {
        stream.cancel();
      },
      onData(handler: (res: HeartbeatResponse) => void): void {
        stream.on('data', (raw: Record<string, unknown>) => {
          handler(decodeHeartbeatResponse(raw ?? {}));
        });
      },
      onError(handler: (err: grpc.ServiceError) => void): void {
        stream.on('error', handler);
      },
      onEnd(handler: () => void): void {
        stream.on('end', handler);
      },
    };
  }

  leaseJob(nodeId: string, availableSlots: string[], timeoutMs?: number): Promise<LeaseJobResponse> {
    const req = {
      node_id: nodeId,
      available_slots: availableSlots,
    };
    return new Promise((resolve, reject) => {
      this.client.LeaseJob(req, this.authMetadata(), this.callOptions(timeoutMs), (err, res) => {
        if (err) {
          reject(err);
          return;
        }
        resolve(decodeLeaseJobResponse(res ?? {}));
      });
    });
  }

  reportResult(req: ReportResultRequest, timeoutMs = 30_000): Promise<ReportResultResponse> {
    const payload = encodeReportResultPayload(req);
    return new Promise((resolve, reject) => {
      this.client.ReportResult(payload, this.authMetadata(), this.callOptions(timeoutMs), (err, res) => {
        if (err) {
          reject(err);
          return;
        }
        resolve({
          accepted: Boolean(res?.accepted),
          job_status: String(res?.job_status ?? ''),
        });
      });
    });
  }

  close(): void {
    this.client.close();
  }
}
