import { describe, expect, it } from 'vitest';
import { Logger, redactSecrets, sanitizeUrl } from '../../src/logger.js';

describe('Logger & secret redaction', () => {
  it('never leaks tokens, cookies, auth_state_json, or proxy credentials', () => {
    const lines: string[] = [];
    const nodeToken = 'secret-node-token-999999999';
    const logger = new Logger({
      level: 'debug',
      component: 'test',
      secrets: [nodeToken],
      sink: (line) => lines.push(line),
    });

    logger.info('processing request with secret-node-token-999999999', {
      auth_state_json: '{"cookies":[{"name":"Session_id","value":"very-secret-cookie"}]}',
      proxy_url: 'http://proxyuser:proxypass@proxy.example.com:8080',
      cookies: 'Session_id=abc123',
      nested: {
        authorization: 'Bearer eyJhbGciOiJIUzI1NiJ9.secret',
        safe_url: 'http://user:pass@shop.local/cart?token=xyz123&item=milk',
      },
    });

    expect(lines).toHaveLength(1);
    const raw = lines[0]!;
    expect(raw).not.toContain(nodeToken);
    expect(raw).not.toContain('very-secret-cookie');
    expect(raw).not.toContain('proxyuser');
    expect(raw).not.toContain('proxypass');
    expect(raw).not.toContain('eyJhbGciOiJIUzI1NiJ9');
    expect(raw).not.toContain('xyz123');
    expect(raw).toContain('item=milk');
  });

  it('sanitizes URLs and inline credentials cleanly', () => {
    expect(sanitizeUrl('http://alice:s3cr3t@10.0.0.2:3128/path?token=abc&foo=bar')).toBe(
      'http://REDACTED@10.0.0.2:3128/path?token=REDACTED&foo=bar',
    );
    expect(redactSecrets('Cookie: Session_id=mysecretvalue\nBearer tok_12345')).not.toContain(
      'mysecretvalue',
    );
  });
});
