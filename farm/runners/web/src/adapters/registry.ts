import { KuperAdapter } from './kuper.js';
import type { MerchantAdapter } from './types.js';
import { YandexLavkaAdapter } from './yandexLavka.js';

export class AdapterRegistry {
  private readonly adapters = new Map<string, MerchantAdapter>();

  register(adapter: MerchantAdapter): this {
    this.adapters.set(adapter.merchantSlug, adapter);
    return this;
  }

  get(merchantSlug: string): MerchantAdapter | undefined {
    return this.adapters.get(merchantSlug);
  }

  listSlugs(): string[] {
    return Array.from(this.adapters.keys());
  }
}

export function createDefaultAdapterRegistry(): AdapterRegistry {
  return new AdapterRegistry().register(new YandexLavkaAdapter()).register(new KuperAdapter());
}
