<template>
  <div class="grid grid-cols-1 gap-3 sm:gap-4" :class="isWorker ? '' : 'xl:grid-cols-2'">
    <!-- 工人工资 TOP5：老板/组长看班组，员工只看自己的项目分布 -->
    <div v-if="!isWorker" class="surface rounded-2xl p-4 sm:p-5">
      <div class="mb-3 flex items-center justify-between gap-2">
        <h3 class="text-sm sm:text-base font-bold text-foreground">工人工资 TOP 5</h3>
        <span class="text-[11px] text-muted-foreground">本月</span>
      </div>
      <div v-if="workerTop.length === 0" class="empty-state !py-6">
        <p>本月暂无工资数据</p>
      </div>
      <div v-else class="space-y-2.5">
        <div v-for="row in workerTop" :key="row.worker_id">
          <div class="mb-1 flex items-center justify-between gap-2 text-xs">
            <span class="min-w-0 truncate font-medium text-foreground">{{ row.worker_name }}</span>
            <span class="shrink-0 tabular-nums text-muted-foreground">{{ fmtMoney(row.work_amount_cents) }}</span>
          </div>
          <div class="h-2 overflow-hidden rounded-full bg-muted">
            <div class="h-full rounded-full bg-brand-gradient" :style="{ width: row.pct + '%' }"></div>
          </div>
        </div>
      </div>
    </div>

    <!-- 项目工资分布：环形图 + 图例 -->
    <div class="surface rounded-2xl p-4 sm:p-5">
      <div class="mb-3 flex items-center justify-between gap-2">
        <h3 class="text-sm sm:text-base font-bold text-foreground">{{ isWorker ? '我的项目工资分布' : '项目工资分布' }}</h3>
        <span class="text-[11px] text-muted-foreground">本月</span>
      </div>
      <div v-if="projectTop.length === 0" class="empty-state !py-6">
        <p>本月暂无项目工资数据</p>
      </div>
      <div v-else class="flex items-center gap-4 sm:gap-5">
        <div class="relative h-24 w-24 shrink-0 rounded-full sm:h-28 sm:w-28"
             :style="{ background: donutBackground }">
          <div class="absolute inset-3 rounded-full bg-surface flex flex-col items-center justify-center">
            <span class="text-[9px] text-muted-foreground">本月工钱</span>
            <span class="mt-0.5 text-xs font-extrabold tabular-nums text-foreground">{{ fmtMoney(projectTotal) }}</span>
          </div>
        </div>
        <div class="min-w-0 flex-1 space-y-1.5">
          <div v-for="row in projectTop" :key="row.name" class="flex items-center gap-2 text-xs">
            <span class="h-2 w-2 shrink-0 rounded-full" :style="{ backgroundColor: row.color }"></span>
            <span class="min-w-0 flex-1 truncate text-foreground">{{ row.name }}</span>
            <span class="shrink-0 tabular-nums text-muted-foreground">{{ row.pct }}%</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { MonthlyStatRow, ProjectStatRow } from '../api/worklog'
import { fmtMoney } from '../utils/format'
import { allocatePercentages } from '../utils/percent'

const props = withDefaults(defineProps<{
  workerRows: MonthlyStatRow[]
  projectRows: ProjectStatRow[]
  isWorker?: boolean
}>(), { isWorker: false })

const palette = ['#f97316', '#14b8a6', '#6366f1', '#ec4899', '#8b5cf6', '#94a3b8']

const workerTop = computed(() => {
  const rows = props.workerRows
    .filter(r => r.work_amount_cents > 0)
    .sort((a, b) => b.work_amount_cents - a.work_amount_cents)
    .slice(0, 5)
  const max = Math.max(1, ...rows.map(r => r.work_amount_cents))
  return rows.map(r => ({ ...r, pct: Math.max(2, Math.round(r.work_amount_cents / max * 100)) }))
})

const projectTop = computed(() => {
  const rows = props.projectRows
    .filter(r => r.work_amount_cents > 0)
    .sort((a, b) => b.work_amount_cents - a.work_amount_cents)
  const top = rows.slice(0, 5).map((r, i) => ({
    name: r.project_name || '未分工地',
    amount: r.work_amount_cents,
    color: palette[i % palette.length],
  }))
  const rest = rows.slice(5).reduce((sum, r) => sum + r.work_amount_cents, 0)
  if (rest > 0) top.push({ name: '其他', amount: rest, color: palette[5] })
  const percentages = allocatePercentages(top.map(r => r.amount))
  return top.map((r, index) => ({ ...r, pct: percentages[index] }))
})

const projectTotal = computed(() => projectTop.value.reduce((sum, r) => sum + r.amount, 0))

const donutBackground = computed(() => {
  if (!projectTop.value.length) return '#e5e7eb'
  let acc = 0
  const stops = projectTop.value.map(r => {
    const start = acc
    acc += r.amount / projectTotal.value * 100
    return `${r.color} ${start.toFixed(2)}% ${acc.toFixed(2)}%`
  })
  return `conic-gradient(${stops.join(', ')})`
})
</script>
