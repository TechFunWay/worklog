<template>
  <div class="page-container animate-fade-in">
    <!-- Hero -->
    <div class="relative overflow-hidden rounded-xl sm:rounded-2xl bg-brand-gradient p-3 sm:p-8 shadow-glow">
      <div class="absolute -top-16 -right-16 w-64 h-64 rounded-full bg-white/10 blur-2xl"></div>
      <div class="relative flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 sm:gap-4">
        <div class="min-w-0">
          <p class="flex flex-wrap items-center gap-1.5 text-white/80 text-xs sm:text-sm font-medium">
            <span>{{ greeting }}，{{ authStore.user?.username || '师傅' }} 👷</span>
            <!-- 版本号在首页左上角（原先放右上角，按用户反馈挪回左侧）；悬停看完整构建信息 -->
            <span
              v-if="versionInfo"
              :title="versionTitle"
              class="inline-flex items-center gap-1 rounded-full bg-white/20 px-1.5 py-0.5 text-[10px] font-medium text-white/90 tabular-nums sm:px-2"
            >
              <span class="w-1.5 h-1.5 rounded-full bg-emerald-300"></span>
              {{ versionInfo }}
            </span>
          </p>
          <h1 class="text-lg sm:text-3xl font-extrabold text-white mt-0.5 sm:mt-1 font-display leading-tight">
            {{ isWorker ? '我的记工月报' : stats.month + ' 记工月报' }}
          </h1>
          <p class="text-white/85 mt-1 sm:mt-2 text-xs sm:text-sm">
            <template v-if="isWorker">
              出勤 {{ workerAtt?.days ?? 0 }} 个工 · {{ workerAtt?.hours ?? 0 }} 小时 · 休 {{ workerAtt?.rest_count ?? 0 }} 天
            </template>
            <template v-else>本月 {{ stats.month_record_count }} 条记工 · 应付 {{ fmtMoney(stats.month_work_cents) }}</template>
          </p>
        </div>
        <RouterLink to="/admin/records" class="btn-premium !w-auto shrink-0 px-4 py-2 text-sm sm:px-6 sm:py-3 sm:text-base">
          <svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/></svg>
          去记工
        </RouterLink>
      </div>
    </div>

    <!-- 待审核提醒：工人扫码/员工提交的报工在这里一键进入审核 -->
    <RouterLink
      v-if="!isWorker && store.pendingReview > 0"
      to="/admin/review"
      class="flex items-center justify-between gap-2 rounded-xl border border-amber-400/40 bg-amber-400/10 px-3 py-2 hover:bg-amber-400/15 transition-colors"
    >
      <span class="min-w-0 flex items-center gap-2.5">
        <span class="w-8 h-8 rounded-full bg-amber-400/20 text-amber-500 flex items-center justify-center text-sm shrink-0">📋</span>
        <span class="text-sm font-semibold text-foreground truncate">有 {{ store.pendingReview }} 笔报工待你审核</span>
      </span>
      <span class="shrink-0 text-sm font-bold text-amber-600 dark:text-amber-300">去审核 →</span>
    </RouterLink>

    <!-- Stat cards -->
    <div class="grid grid-cols-2 xl:grid-cols-4 gap-2 sm:gap-4">
      <div v-for="card in statCards" :key="card.label" class="surface rounded-xl sm:rounded-2xl p-2.5 sm:p-5">
        <div class="flex items-center justify-between gap-1.5">
          <span class="text-xs sm:text-sm text-muted-foreground font-medium whitespace-nowrap min-w-0 truncate">{{ card.label }}</span>
          <span class="w-7 h-7 sm:w-9 sm:h-9 rounded-xl flex items-center justify-center text-sm sm:text-lg shrink-0" :class="card.bg">{{ card.icon }}</span>
        </div>
        <div class="text-base sm:text-2xl font-extrabold text-foreground mt-1 sm:mt-2 font-display tabular-nums leading-tight">{{ card.value }}</div>
        <div v-if="card.sub" class="text-xs text-muted-foreground mt-0.5 sm:mt-1">{{ card.sub }}</div>
      </div>

      <!-- 待付款 = 已结算但没付清（欠薪），与上面「待结算」（还没算账）是两回事，
           两个数不能混，所以标题与颜色都分开；手机端占满一行，宽屏是第五张卡。 -->
      <RouterLink
        v-if="!isWorker && dueCents > 0"
        to="/admin/settlements?tab=due"
        class="surface rounded-xl sm:rounded-2xl col-span-2 xl:col-span-1 p-2.5 sm:p-5 flex items-center justify-between gap-2 hover:-translate-y-0.5 transition-transform"
      >
        <span class="min-w-0">
          <span class="block whitespace-nowrap text-xs font-medium text-muted-foreground sm:text-sm">待付款（已结未付清）</span>
          <span class="mt-1.5 block text-lg font-extrabold leading-tight text-red-500 tabular-nums font-display sm:mt-2 sm:text-2xl">{{ fmtMoney(dueCents) }}</span>
          <span class="mt-0.5 block text-xs text-muted-foreground">{{ dueCount }} 笔 · 点开登记付款 →</span>
        </span>
        <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-xl bg-red-400/15 text-sm text-red-500 sm:h-9 sm:w-9 sm:text-lg">💰</span>
      </RouterLink>
    </div>

    <!-- 图表：工人工资 TOP5 与项目工资分布 -->
    <DashboardCharts :worker-rows="workerRows" :project-rows="projectRows" :is-worker="isWorker" />

    <!-- 未结算提醒 -->
    <div class="surface rounded-xl sm:rounded-2xl p-3 sm:p-6">
      <div class="flex items-center justify-between mb-3 sm:mb-4">
        <h3 class="text-sm sm:text-base font-bold text-foreground flex items-center gap-2">
          <span class="w-2 h-2 rounded-full bg-amber-400 animate-pulse"></span>
          {{ isWorker ? '未结工资明细' : '待结算工资' }}
        </h3>
        <RouterLink to="/admin/settlements" class="text-sm text-brand-600 dark:text-brand-400 font-semibold hover:underline">
          {{ isWorker ? '查看全部 →' : '去结算 →' }}
        </RouterLink>
      </div>
      <div v-if="unsettled.length === 0" class="empty-state !py-6">
        <p>目前没有待结算的记工，干完活记得来结算 👌</p>
      </div>
      <div v-else class="divide-y divide-border">
        <div v-for="row in unsettled" :key="row.worker_id" class="flex items-center justify-between py-1.5 sm:py-3 gap-2 sm:gap-3">
          <div class="flex items-center gap-2.5 sm:gap-3 min-w-0">
            <div class="w-8 h-8 sm:w-9 sm:h-9 rounded-full bg-brand-gradient text-white text-sm font-bold flex items-center justify-center shrink-0">
              {{ row.worker_name.charAt(0) }}
            </div>
            <div class="min-w-0">
              <div class="text-sm font-semibold text-foreground truncate">{{ row.worker_name }}</div>
              <div class="text-xs text-muted-foreground">{{ row.record_count }} 笔记工 · {{ row.earliest_date }} 起</div>
            </div>
          </div>
          <div class="text-right shrink-0">
            <div class="text-sm font-bold tabular-nums" :class="row.payable_cents < 0 ? 'text-red-500' : 'text-foreground'">
              {{ fmtMoney(row.payable_cents) }}
            </div>
            <div v-if="row.advance_amount_cents > 0" class="text-xs text-muted-foreground">已借支 {{ fmtMoney(row.advance_amount_cents) }}</div>
          </div>
        </div>
      </div>
    </div>

    <!-- Quick actions -->
    <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5 sm:gap-3">
      <RouterLink v-for="a in quickActions" :key="a.to" :to="a.to" class="surface rounded-xl sm:rounded-2xl px-2.5 py-2 sm:p-4 flex items-center gap-2 sm:gap-3 hover:-translate-y-0.5 transition-transform">
        <span class="w-9 h-9 sm:w-10 sm:h-10 rounded-xl bg-muted flex items-center justify-center text-lg sm:text-xl shrink-0">{{ a.icon }}</span>
        <span class="text-sm font-semibold text-foreground">{{ a.label }}</span>
      </RouterLink>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { RouterLink } from 'vue-router'
import { useAuthStore } from '../stores/auth'
import { useWorklogStore } from '../stores/worklog'
import { statsDashboard, statsMonthly, statsByProject, unsettledList, getAttendance, type DashboardStats, type MonthlyStatRow, type ProjectStatRow, type workerUnsettledRow } from '../api/worklog'
import { fmtMoney } from '../utils/format'
import { getVersion } from '../api/config'
import DashboardCharts from '../components/DashboardCharts.vue'

const authStore = useAuthStore()
const store = useWorklogStore()
const isWorker = computed(() => store.isWorker)

const greeting = computed(() => {
  const h = new Date().getHours()
  if (h < 6) return '凌晨好'
  if (h < 12) return '早上好'
  if (h < 14) return '中午好'
  if (h < 18) return '下午好'
  return '晚上好'
})

const stats = ref<DashboardStats>({
  month: '', worker_count: 0, month_record_count: 0, month_work_cents: 0,
  unsettled_cents: 0, unsettled_count: 0, advance_cents: 0, settled_cents: 0,
})
const unsettled = ref<workerUnsettledRow[]>([])
const workerAtt = ref<{ days: number; hours: number; rest_count: number } | null>(null)
const workerRows = ref<MonthlyStatRow[]>([])
const projectRows = ref<ProjectStatRow[]>([])
const versionInfo = ref('')
const versionTitle = ref('')

const statCards = computed(() => [
  { label: isWorker.value ? '本月工钱' : '本月应付工资', value: fmtMoney(stats.value.month_work_cents), icon: '💰', bg: 'bg-amber-400/15 text-amber-500', sub: `${stats.value.month_record_count} 条记工` },
  { label: isWorker.value ? '我的未结工资' : '待结算', value: fmtMoney(stats.value.unsettled_cents), icon: '⏳', bg: 'bg-orange-400/15 text-orange-500', sub: `${stats.value.unsettled_count} 笔未结` },
  { label: isWorker.value ? '我的借支' : '借支中', value: fmtMoney(stats.value.advance_cents), icon: '💸', bg: 'bg-red-400/15 text-red-500', sub: '未结算借支' },
  { label: isWorker.value ? '累计已结工资' : '累计已结', value: fmtMoney(stats.value.settled_cents), icon: '✅', bg: 'bg-emerald-400/15 text-emerald-500', sub: '历史结算合计' },
])

// 待付款指标（v0.6.0）：老后端没这两个字段时不显示这张卡
const dueCents = computed(() => stats.value.due_cents ?? 0)
const dueCount = computed(() => stats.value.due_count ?? 0)

const quickActions = computed(() => isWorker.value
  ? [
      { to: '/admin/records', label: '记工', icon: '📝' },
      { to: '/admin/attendance', label: '考勤表', icon: '📅' },
      { to: '/admin/settlements', label: '未结/已结', icon: '🧾' },
      { to: '/admin/team', label: '我的班组', icon: '👷' },
    ]
  : [
      { to: '/admin/records', label: '记工', icon: '📝' },
      { to: '/admin/advances', label: '记借支', icon: '🧾' },
      { to: '/admin/workers', label: '工人管理', icon: '👷' },
      { to: '/admin/data', label: '数据备份', icon: '📦' },
    ])

onMounted(async () => {
  await store.load()
  await store.refreshReview()
  try {
    const v = await getVersion()
    if (v.data?.code === 0) {
      const d = v.data.data
      versionInfo.value = `${d.version}`
      versionTitle.value = [d.appName, d.version, d.buildTime, d.gitCommit].filter(Boolean).join(' · ')
    }
  } catch {}
  try {
    const d = await statsDashboard()
    if (d.data?.code === 0) stats.value = d.data.data
    const now = new Date()
    const year = now.getFullYear()
    const month = now.getMonth() + 1
    if (store.isWorker) {
      const att = await getAttendance({ year, month })
      if (att.data?.code === 0) workerAtt.value = att.data.data
    } else {
      const u = await unsettledList()
      if (u.data?.code === 0) unsettled.value = u.data.data.slice(0, 6)
    }
    const [monthly, projects] = await Promise.allSettled([
      statsMonthly({ year, month }),
      statsByProject({ year, month }),
    ])
    if (monthly.status === 'fulfilled' && monthly.value.data?.code === 0) {
      workerRows.value = monthly.value.data.data?.rows || []
    }
    if (projects.status === 'fulfilled' && projects.value.data?.code === 0) {
      projectRows.value = projects.value.data.data?.rows || []
    }
  } catch {}
})
</script>