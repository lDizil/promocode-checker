export type LogLevel = 'debug' | 'info' | 'warn' | 'error';

const LEVEL_WEIGHT: Record<LogLevel, number> = {
  debug: 10,
  info: 20,
  warn: 30,
  error: 40,
};

const SENSITIVE_KEY_PATTERN =
  /(auth_state|cookie|token|password|passwd|secret|authorization|session_id|proxy_url|credential|private_key|api_key)/i;

const URL_CREDENTIALS_PATTERN = /([a-z][a-z0-9+.-]*:\/\/)([^/@\s]+@)/gi;
const BEARER_PATTERN = /(Bearer\s+)[A-Za-z0-9._~+/=-]+/gi;
const COOKIE_HEADER_PATTERN = /((?:set-)?cookie\s*[:=]\s*)([^\r\n]+)/gi;
const QUERY_SECRET_PATTERN =
  /([?&](?:token|access_token|auth|auth_state|key|api_key|secret|password|session|session_id|sig|signature|cookie|jwt)=)([^&#\s]+)/gi;

const SENSITIVE_QUERY_KEYS = new Set([
  'token',
  'access_token',
  'auth',
  'auth_state',
  'key',
  'api_key',
  'secret',
  'password',
  'session',
  'session_id',
  'sig',
  'signature',
  'cookie',
  'jwt',
]);

export function sanitizeUrl(rawUrl: string): string {
  try {
    const parsed = new URL(rawUrl);
    const hasAuth = Boolean(parsed.username || parsed.password);
    parsed.username = '';
    parsed.password = '';
    for (const key of Array.from(parsed.searchParams.keys())) {
      if (SENSITIVE_QUERY_KEYS.has(key.toLowerCase())) {
        parsed.searchParams.set(key, 'REDACTED');
      }
    }
    const base = `${parsed.protocol}//${hasAuth ? 'REDACTED@' : ''}${parsed.host}${parsed.pathname}${parsed.search}`;
    return base;
  } catch {
    return redactSecrets(rawUrl);
  }
}

export function redactSecrets(input: string, extraSecrets: readonly string[] = []): string {
  let out = input
    .replace(URL_CREDENTIALS_PATTERN, '$1REDACTED@')
    .replace(BEARER_PATTERN, '$1[REDACTED]')
    .replace(COOKIE_HEADER_PATTERN, '$1[REDACTED]')
    .replace(QUERY_SECRET_PATTERN, '$1REDACTED');

  for (const secret of extraSecrets) {
    if (secret && secret.length >= 4) {
      out = out.split(secret).join('[REDACTED]');
    }
  }
  return out;
}

function sanitizeValue(value: unknown, extraSecrets: readonly string[], depth = 0): unknown {
  if (depth > 6) {
    return '[TRUNCATED]';
  }
  if (value === null || value === undefined) {
    return value;
  }
  if (typeof value === 'string') {
    return redactSecrets(value, extraSecrets);
  }
  if (typeof value === 'number' || typeof value === 'boolean') {
    return value;
  }
  if (value instanceof Error) {
    return {
      name: value.name,
      message: redactSecrets(value.message, extraSecrets),
    };
  }
  if (Buffer.isBuffer(value)) {
    return `[Buffer length=${value.length}]`;
  }
  if (Array.isArray(value)) {
    return value.map((item) => sanitizeValue(item, extraSecrets, depth + 1));
  }
  if (typeof value === 'object') {
    const sanitized: Record<string, unknown> = {};
    for (const [key, val] of Object.entries(value as Record<string, unknown>)) {
      if (SENSITIVE_KEY_PATTERN.test(key)) {
        sanitized[key] = '[REDACTED]';
      } else {
        sanitized[key] = sanitizeValue(val, extraSecrets, depth + 1);
      }
    }
    return sanitized;
  }
  return String(value);
}

export interface LoggerOptions {
  level?: LogLevel;
  component?: string;
  secrets?: string[];
  sink?: (line: string) => void;
}

export class Logger {
  private readonly minWeight: number;
  private readonly component: string;
  private readonly secrets: string[];
  private readonly sink: (line: string) => void;

  constructor(options: LoggerOptions = {}) {
    this.minWeight = LEVEL_WEIGHT[options.level ?? 'info'];
    this.component = options.component ?? 'web-runner';
    this.secrets = (options.secrets ?? []).filter((s) => s.length >= 4);
    this.sink = options.sink ?? ((line: string) => process.stdout.write(`${line}\n`));
  }

  child(component: string, extraSecrets: string[] = []): Logger {
    const levelEntry = (Object.entries(LEVEL_WEIGHT).find(([, w]) => w === this.minWeight)?.[0] ??
      'info') as LogLevel;
    return new Logger({
      level: levelEntry,
      component: `${this.component}.${component}`,
      secrets: [...this.secrets, ...extraSecrets],
      sink: this.sink,
    });
  }

  debug(msg: string, fields?: Record<string, unknown>): void {
    this.emit('debug', msg, fields);
  }

  info(msg: string, fields?: Record<string, unknown>): void {
    this.emit('info', msg, fields);
  }

  warn(msg: string, fields?: Record<string, unknown>): void {
    this.emit('warn', msg, fields);
  }

  error(msg: string, fields?: Record<string, unknown>): void {
    this.emit('error', msg, fields);
  }

  private emit(level: LogLevel, msg: string, fields?: Record<string, unknown>): void {
    if (LEVEL_WEIGHT[level] < this.minWeight) {
      return;
    }
    const payload: Record<string, unknown> = {
      ts: new Date().toISOString(),
      level,
      component: this.component,
      msg: redactSecrets(msg, this.secrets),
    };
    if (fields) {
      const cleanFields = sanitizeValue(fields, this.secrets) as Record<string, unknown>;
      for (const [key, val] of Object.entries(cleanFields)) {
        payload[key] = val;
      }
    }
    this.sink(JSON.stringify(payload));
  }
}
