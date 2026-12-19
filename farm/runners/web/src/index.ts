import { chromium } from 'playwright';
import { createDefaultAdapterRegistry } from './adapters/registry.js';
import { FarmGrpcClient } from './agent/grpcClient.js';
import { RunnerLoop } from './agent/runnerLoop.js';
import { PlaywrightJobExecutor } from './browser/executor.js';
import { buildDeviceDescriptors, loadConfig } from './config.js';
import { Logger, redactSecrets } from './logger.js';

async function main(): Promise<void> {
  const config = loadConfig(process.env);
  const logger = new Logger({
    level: config.logLevel,
    component: 'farm-web-runner',
    secrets: [config.nodeToken],
  });

  const registry = createDefaultAdapterRegistry();
  const devices = buildDeviceDescriptors(config.webSlots, config.platforms);

  logger.info('starting Checker Farm Web Runner Node', {
    node_name: config.nodeName,
    node_version: config.nodeVersion,
    grpc_addr: config.grpcAddr,
    tls_enabled: config.tls.enabled,
    platforms: config.platforms,
    slots: devices.map((d) => `${d.external_id}(${d.platform})`),
    max_concurrent_browsers: config.maxConcurrentBrowsers,
    adapters: registry.listSlugs(),
    headless: config.headless,
  });

  const browser = await chromium.launch({
    headless: config.headless,
    args: config.chromeArgs,
  });

  const client = new FarmGrpcClient({
    grpcAddr: config.grpcAddr,
    nodeToken: config.nodeToken,
    protoPath: config.protoPath,
    tls: config.tls,
  });

  const executor = new PlaywrightJobExecutor({
    browser,
    registry,
    logger,
    adapterOverrides: config.adapterOverrides,
  });

  const loop = new RunnerLoop({
    client,
    executor,
    logger,
    nodeName: config.nodeName,
    nodeVersion: config.nodeVersion,
    devices,
    maxConcurrentBrowsers: config.maxConcurrentBrowsers,
    pollIntervalMs: config.pollIntervalMs,
    shutdownTimeoutMs: config.shutdownTimeoutMs,
    metadata: {
      runner: 'playwright-web',
      adapters: registry.listSlugs().join(','),
      max_concurrent_browsers: String(config.maxConcurrentBrowsers),
    },
  });

  let shuttingDown = false;
  const handleSignal = (signal: NodeJS.Signals) => {
    if (shuttingDown) {
      return;
    }
    shuttingDown = true;
    logger.info('received shutdown signal', { signal });
    void loop
      .stop()
      .catch((err) => {
        logger.error('error during runner loop shutdown', { error: err });
      })
      .finally(async () => {
        client.close();
        try {
          await browser.close();
        } catch (err) {
          logger.warn('error closing Playwright browser', { error: err });
        }
        logger.info('web runner shutdown complete');
      });
  };

  process.on('SIGINT', () => handleSignal('SIGINT'));
  process.on('SIGTERM', () => handleSignal('SIGTERM'));

  try {
    await loop.start();
  } finally {
    if (!shuttingDown) {
      client.close();
      await browser.close().catch(() => {});
    }
  }
}

main().catch((err) => {
  const rawMessage = err instanceof Error ? err.message : String(err);
  const nodeToken = (process.env.FARM_NODE_TOKEN ?? '').trim();
  const safeMessage = redactSecrets(rawMessage, nodeToken ? [nodeToken] : []);
  process.stderr.write(`${JSON.stringify({ ts: new Date().toISOString(), level: 'error', msg: safeMessage })}\n`);
  process.exitCode = 1;
});
