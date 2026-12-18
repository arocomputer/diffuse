const prices: Record<string, number> = { pencil: 2 }

export function price(sku: string): number {
  return prices[sku] ?? 0
}
