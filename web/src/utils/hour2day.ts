export type RoundingMode = 'ceil' | 'floor' | 'round' | 'half'

export function roundHoursToDays(hours: number | string, perDay: number | string, mode: RoundingMode): number {
  const h = Number(hours)
  const base = Number(perDay)
  if (!Number.isFinite(h) || !Number.isFinite(base) || h <= 0 || base <= 0) return 0
  const q = h / base
  if (mode === 'floor') return Math.floor(q + 1e-9)
  if (mode === 'round') return Math.floor(q + 0.5 + 1e-9)
  // 按半天计：以 0.5 天为一个计工单位，不足半天按半天（4h/8h=0.5 → 0.5 天）。
  if (mode === 'half') return Math.ceil(q * 2 - 1e-9) / 2
  return Math.ceil(q - 1e-9)
}

export function computeSplitDays(
  normalHours: number | string,
  overtimeHours: number | string,
  normalPerDay: number | string,
  overtimePerDay: number | string,
  mode: RoundingMode,
) {
  const normalDays = roundHoursToDays(normalHours, normalPerDay, mode)
  const overtimeDays = roundHoursToDays(overtimeHours, overtimePerDay, mode)
  return { normalDays, overtimeDays, totalDays: normalDays + overtimeDays }
}

export function roundingLabel(mode: RoundingMode) {
  if (mode === 'floor') return '不足不计'
  if (mode === 'round') return '四舍五入'
  if (mode === 'half') return '按半天计'
  return '不足按一天'
}