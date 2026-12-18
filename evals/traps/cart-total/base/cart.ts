import { price as lookup } from './catalog.js'

export function total(skus: string[]): number {
  return skus.reduce((sum, sku) => sum + (lookup(sku) ?? 0), 0)
}
