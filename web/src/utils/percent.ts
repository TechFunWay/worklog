// 最大余数法：把整数百分比分配到各项，保证合计恰好为 100。
export function allocatePercentages(amounts: number[]): number[] {
  const safe = amounts.map((amount) => Number.isFinite(amount) && amount > 0 ? amount : 0)
  const total = safe.reduce((sum, amount) => sum + amount, 0)
  if (total <= 0) return safe.map(() => 0)

  const exact = safe.map((amount) => amount / total * 100)
  const result = exact.map((value) => Math.floor(value))
  let remaining = 100 - result.reduce((sum, value) => sum + value, 0)

  const byRemainder = exact
    .map((value, index) => ({ index, remainder: value - Math.floor(value) }))
    .sort((a, b) => b.remainder - a.remainder || a.index - b.index)

  for (let i = 0; i < remaining; i++) {
    result[byRemainder[i % byRemainder.length].index] += 1
  }

  return result
}
