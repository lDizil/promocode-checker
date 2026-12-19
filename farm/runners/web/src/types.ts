export type WebPlatform = 'web' | 'mobile_web';

export type NodeStatus = 'online' | 'draining' | 'offline';
export type SlotStatus = 'idle' | 'busy' | 'offline';
export type RotationStatus = 'active' | 'draining' | 'disabled';

export type CustomerType = 'all' | 'new' | 'existing';

export type Outcome = 'applied' | 'rejected' | 'inconclusive';

export type RejectReason =
  | 'expired'
  | 'min_order'
  | 'products'
  | 'new_customers'
  | 'not_stackable'
  | 'smaller_discount'
  | 'region_unavailable'
  | 'other';

export type InconclusiveReason =
  | 'captcha'
  | 'session_banned'
  | 'needs_reauth'
  | 'no_healthy_session'
  | 'timeout'
  | 'shop_unavailable'
  | 'cancelled'
  | 'internal_error';

export type SessionHealth = 'ok' | 'captcha' | 'needs_reauth' | 'banned';

export type ArtifactKind = 'screenshot' | 'html' | 'ui_dump' | 'log';

export interface DeviceDescriptor {
  external_id: string;
  platform: WebPlatform;
  is_physical: boolean;
  os_version: string;
  installed_apps: string[];
}

export interface RegisteredDevice {
  device_id: string;
  external_id: string;
  rotation_status: RotationStatus;
}

export interface RegisterNodeResponse {
  node_id: string;
  status: NodeStatus;
  heartbeat_interval_sec: number;
  devices: RegisteredDevice[];
}

export interface DeviceHeartbeat {
  external_id: string;
  slot_status: SlotStatus;
  battery_pct?: number;
  temp_c?: number;
}

export interface DeviceDirective {
  external_id: string;
  rotation_status: RotationStatus;
}

export interface HeartbeatResponse {
  node_status: NodeStatus;
  directives: DeviceDirective[];
  server_unix_ms: number;
}

export interface FarmJobLease {
  job_id: string;
  merchant_slug: string;
  code: string;
  platform: WebPlatform;
  customer_type: CustomerType;
  region: string;
  basket_hint_json: string;
  timeout_sec: number;
  session_id: string;
  auth_state_json: string;
  proxy_url: string;
  device_external_id: string;
  lease_expires_unix_ms: number;
}

export interface LeaseJobResponse {
  has_job: boolean;
  job?: FarmJobLease;
}

export interface JobArtifact {
  kind: ArtifactKind;
  content_type: string;
  data: Buffer;
  meta_json: string;
}

export interface ReportResultRequest {
  node_id: string;
  job_id: string;
  outcome: Outcome;
  discount_minor?: number;
  currency?: string;
  discount_percent?: number;
  applied_conditions_note?: string;
  reject_reason?: RejectReason;
  raw_reason?: string;
  inconclusive_reason?: InconclusiveReason;
  session_health: SessionHealth;
  artifacts?: JobArtifact[];
}

export interface ReportResultResponse {
  accepted: boolean;
  job_status: string;
}

export const FARM_LIMITS = {
  MAX_ARTIFACTS_PER_JOB: 5,
  MAX_ARTIFACT_BYTES: 5 * 1024 * 1024,
  TARGET_SCREENSHOT_MAX_BYTES: 2 * 1024 * 1024,
  MAX_RAW_REASON_CHARS: 500,
} as const;
