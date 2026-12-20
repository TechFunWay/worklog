<template>
  <div class="page-container">
    <PageHeader title="班次规则" description="按小时记工、按天计价：设定每个班次多少小时算一天" />

    <div class="surface rounded-2xl p-3.5 sm:p-5 space-y-3">
      <div class="rounded-xl border border-brand-500/20 bg-brand-500/10 px-3 py-2 text-[11px] leading-relaxed text-brand-700 dark:text-brand-300 sm:text-xs">
        适用于「单价按天算、工时按小时统计」的工地：白班 8 小时算一天、夜班 6 小时算一天。
        同一天白班夜班各记一条，系统各自折算后相加，不会出现小数点的时薪。
      </div>
      <div class="flex items-center justify-between gap-2">
        <div class="text-sm font-bold text-foreground">班次（{{ rules.length }}/20）</div>
        <button class="btn-brand !px-3 min-h-11 text-xs" :disabled="rules.length >= 20" @click="openEditor()">＋ 新建班次</button>
      </div>

      <div v-if="rules.length === 0" class="py-10 text-center text-sm text-muted-foreground">
        还没有班次规则。点「新建班次」添加，例如「白班 8 小时」「夜班 6 小时」。
      </div>

      <div v-else class="space-y-2">
        <div v-for="r in rules" :key="r.id" class="rounded-xl border border-border bg-surface/80 px-3 py-2.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span class="font-semibold text-foreground">{{ r.name }}</span>
                <span class="badge" :class="r.enabled ? 'bg-brand-500/10 text-brand-600 dark:text-brand-400' : 'bg-muted text-muted-foreground'">
                  {{ r.enabled ? '启用' : '停用' }}
                </span>
              </div>
              <div class="mt-0.5 text-xs text-muted-foreground">
                <span class="font-semibold text-foreground">{{ r.hours_per_day }} 小时</span> = 1 天
                <span v-if="r.start_time && r.end_time"> · {{ r.start_time }}–{{ r.end_time }}（{{ shiftHours(r) }} 小时）</span>
              </div>
              <div class="mt-0.5 text-[11px] text-brand-600 dark:text-brand-400">
                工时统计：正常 {{ r.hours_per_day }}h=1天 · 加班 {{ r.overtime_hours_per_day || r.hours_per_day }}h=1天 · {{ roundingLabel(r.rounding_mode || 'ceil') }}
              </div>
              <div v-if="r.overtime_after_hours" class="mt-0.5 text-[11px] text-amber-600 dark:text-amber-400">
                超过 {{ r.overtime_after_hours }} 小时算加班
                <span v-if="r.overtime_multiplier"> · {{ r.overtime_multiplier }} 倍</span>
              </div>
            </div>
            <div class="flex flex-wrap items-center gap-1.5">
              <button class="btn-ghost !px-3 min-h-11 text-xs" @click="openEditor(r)">编辑</button>
              <button class="btn-ghost !px-3 min-h-11 text-xs" @click="toggleEnabled(r)">{{ r.enabled ? '停用' : '启用' }}</button>
              <button class="btn-ghost !px-3 min-h-11 text-xs !text-red-500" @click="askDelete(r)">删除</button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <Modal v-model="editorOpen" :title="editing ? '编辑班次' : '新建班次'">
      <div class="space-y-3">
        <div class="grid grid-cols-2 gap-3">
          <div class="flex flex-col">
            <label class="mb-1 block text-xs font-medium text-foreground">班次名称</label>
            <input v-model="form.name" class="input-field" placeholder="如 白班" maxlength="20" />
          </div>
          <div class="flex flex-col">
            <label class="mb-1 block text-xs font-medium text-foreground">多少小时算一天</label>
            <input v-model="form.hours_per_day" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 8" />
          </div>
        </div>

        <div class="rounded-xl border border-border bg-muted/40 px-3 py-2.5 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <div class="min-w-0">
              <div class="text-xs font-semibold text-foreground">按起止时间自动算工时</div>
              <div class="text-[11px] leading-relaxed text-muted-foreground">开启后记工填起止时间自动算小时数，跨零点也能算。</div>
            </div>
            <button type="button" role="switch" :aria-checked="useTimeRange"
                    class="relative shrink-0 w-12 h-7 rounded-full transition-colors"
                    :class="useTimeRange ? 'bg-brand-500' : 'bg-muted-foreground/30'"
                    @click="toggleTimeRange">
              <span class="absolute top-0.5 w-6 h-6 rounded-full bg-white shadow transition-all" :class="useTimeRange ? 'left-[22px]' : 'left-0.5'"></span>
            </button>
          </div>
          <div v-if="useTimeRange" class="grid grid-cols-2 gap-3">
            <div class="flex flex-col">
              <label class="mb-1 block text-[11px] text-muted-foreground">开始时间</label>
              <input v-model="form.start_time" type="time" class="input-field" />
            </div>
            <div class="flex flex-col">
              <label class="mb-1 block text-[11px] text-muted-foreground">结束时间</label>
              <input v-model="form.end_time" type="time" class="input-field" />
            </div>
          </div>
        </div>

        <div class="rounded-xl border border-border bg-muted/40 px-3 py-2.5 space-y-2">
          <div class="text-xs font-semibold text-foreground">加班（选填）</div>
          <div class="grid grid-cols-2 gap-3">
            <div class="flex flex-col">
              <label class="mb-1 block text-[11px] text-muted-foreground">当天超过多少小时算加班</label>
              <input v-model="form.overtime_after_hours" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="留空不启用" />
            </div>
            <div class="flex flex-col">
              <label class="mb-1 block text-[11px] text-muted-foreground">加班倍率</label>
              <input v-model="form.overtime_multiplier" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 1.5" />
            </div>
          </div>
        </div>

        <div class="rounded-xl border border-border bg-muted/40 px-3 py-2.5 space-y-2">
          <div class="text-xs font-semibold text-foreground">工时统计（正常 + 加班）</div>
          <div class="grid grid-cols-2 gap-3">
            <div class="flex flex-col">
              <label class="mb-1 block text-[11px] text-muted-foreground">加班多少小时算一天</label>
              <input v-model="form.overtime_hours_per_day" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="留空沿用正常基数" />
            </div>
            <div class="flex flex-col">
              <label class="mb-1 block text-[11px] text-muted-foreground">不足一个计工单位</label>
              <select v-model="form.rounding_mode" class="input-field">
                <option value="ceil">不足按一天</option>
                <option value="floor">不足不计</option>
                <option value="round">四舍五入</option>
                <option value="half">按半天计</option>
              </select>
            </div>
          </div>
          <p class="text-[10px] leading-relaxed text-muted-foreground">正常工时与加班工时分别按各自基数取整，再相加乘日单价；加班与正常同价。</p>
        </div>

        <div v-if="previewText" class="rounded-xl bg-brand-500/10 px-3 py-2 text-[11px] leading-relaxed text-brand-700 dark:text-brand-300 sm:text-xs">
          {{ previewText }}
        </div>

        <div class="flex gap-2 pt-1">
          <button class="btn-ghost flex-1 min-h-11" @click="editorOpen = false">取消</button>
          <button class="btn-brand flex-1 min-h-11" :disabled="saving" @click="save">保存</button>
        </div>
      </div>
    </Modal>

    <ConfirmDialog v-model="confirmOpen" title="删除班次" :message="confirmMessage" confirm-text="删除" confirm-type="danger" @confirm="confirmAction()" />
    <Toast :message="toastMsg" :type="toastType" />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import PageHeader from '../components/PageHeader.vue'
import Modal from '../components/Modal.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Toast from '../components/Toast.vue'
import { listShiftRules, createShiftRule, updateShiftRule, deleteShiftRule, type ShiftRule } from '../api/worklog'
import { roundingLabel } from '../utils/hour2day'

const rules = ref<ShiftRule[]>([])
const saving = ref(false)
const toastMsg = ref('')
const toastType = ref<'success' | 'error'>('success')

const editorOpen = ref(false)
const editing = ref<ShiftRule | null>(null)
const useTimeRange = ref(false)
const form = ref({
  name: '',
  hours_per_day: '8',
  start_time: '',
  end_time: '',
  overtime_after_hours: '',
  overtime_multiplier: '',
  overtime_hours_per_day: '',
  rounding_mode: 'ceil' as 'ceil' | 'floor' | 'round' | 'half',
})

const confirmOpen = ref(false)
const confirmMessage = ref('')
const confirmAction = ref<() => void | Promise<void>>(() => {})

function toast(msg: string, type: 'success' | 'error' = 'success') {
  toastMsg.value = msg
  toastType.value = type
  setTimeout(() => (toastMsg.value = ''), 3000)
}

function askConfirm(message: string, action: () => void | Promise<void>) {
  confirmMessage.value = message
  confirmAction.value = action
  confirmOpen.value = true
}

// 起止时间折算的小时数（跨零点处理），只用于界面展示。
function shiftHours(r: ShiftRule): string {
  if (!r.start_time || !r.end_time) return ''
  const [sh, sm] = r.start_time.split(':').map(Number)
  const [eh, em] = r.end_time.split(':').map(Number)
  let diff = eh * 60 + em - (sh * 60 + sm)
  if (diff < 0) diff += 24 * 60
  else if (diff === 0) diff = 24 * 60
  return String(diff / 60)
}

// 实时预览：按当前填写的基数演示「8 小时 = 几天」。
const previewText = computed(() => {
  const base = Number(form.value.hours_per_day)
  if (!Number.isFinite(base) || base <= 0) return ''
  const sample = base * 1.5
  const days = (sample / base).toFixed(2).replace(/\.?0+$/, '')
  return `旧折天举例：干 ${sample} 小时 = ${days} 天。工时统计：正常与加班分别取整（${roundingLabel(form.value.rounding_mode)}），再相加乘日单价。`
})

async function load() {
  try {
    const res = await listShiftRules()
    if (res.data?.code === 0) rules.value = res.data.data?.rules || []
  } catch {
    toast('加载班次失败', 'error')
  }
}

function toggleTimeRange() {
  useTimeRange.value = !useTimeRange.value
  if (!useTimeRange.value) {
    form.value.start_time = ''
    form.value.end_time = ''
  }
}

function openEditor(r?: ShiftRule) {
  editing.value = r || null
  if (r) {
    form.value = {
      name: r.name,
      hours_per_day: r.hours_per_day,
      start_time: r.start_time || '',
      end_time: r.end_time || '',
      overtime_after_hours: r.overtime_after_hours || '',
      overtime_multiplier: r.overtime_multiplier || '',
      overtime_hours_per_day: r.overtime_hours_per_day || '',
      rounding_mode: r.rounding_mode || 'ceil',
    }
    useTimeRange.value = !!(r.start_time && r.end_time)
  } else {
    form.value = { name: '', hours_per_day: '8', start_time: '', end_time: '', overtime_after_hours: '', overtime_multiplier: '', overtime_hours_per_day: '', rounding_mode: 'ceil' }
    useTimeRange.value = false
  }
  editorOpen.value = true
}

async function save() {
  if (!form.value.name.trim()) return toast('请填写班次名称', 'error')
  const base = Number(form.value.hours_per_day)
  if (!Number.isFinite(base) || base <= 0) return toast('多少小时算一天要填大于 0 的数字', 'error')
  if (useTimeRange.value && (!form.value.start_time || !form.value.end_time)) {
    return toast('起止时间要一起填', 'error')
  }
  saving.value = true
  const payload = {
    name: form.value.name.trim(),
    hours_per_day: String(form.value.hours_per_day).trim(),
    start_time: useTimeRange.value ? form.value.start_time : '',
    end_time: useTimeRange.value ? form.value.end_time : '',
    overtime_after_hours: String(form.value.overtime_after_hours || '').trim(),
    overtime_multiplier: String(form.value.overtime_multiplier || '').trim(),
    overtime_hours_per_day: String(form.value.overtime_hours_per_day || '').trim(),
    rounding_mode: form.value.rounding_mode,
    enabled: editing.value ? editing.value.enabled : true,
  }
  try {
    const res = editing.value
      ? await updateShiftRule(editing.value.id, payload)
      : await createShiftRule(payload)
    if (res.data?.code === 0) {
      editorOpen.value = false
      toast(editing.value ? '班次已更新' : '班次已创建')
      await load()
    } else toast(res.data?.message || '保存失败', 'error')
  } catch (e: any) {
    toast(e.response?.data?.message || '保存失败', 'error')
  } finally {
    saving.value = false
  }
}

async function toggleEnabled(r: ShiftRule) {
  try {
    const res = await updateShiftRule(r.id, { ...r, enabled: !r.enabled })
    if (res.data?.code === 0) {
      toast(r.enabled ? '班次已停用' : '班次已启用')
      await load()
    } else toast(res.data?.message || '操作失败', 'error')
  } catch (e: any) {
    toast(e.response?.data?.message || '操作失败', 'error')
  }
}

function askDelete(r: ShiftRule) {
  askConfirm(`确定删除班次「${r.name}」？已被记工使用的班次只会停用，历史记录保留。`, async () => {
    try {
      const res = await deleteShiftRule(r.id)
      if (res.data?.code === 0) {
        toast(res.data.data?.disabled ? '该班次已被使用，已停用' : '班次已删除')
        await load()
      } else toast(res.data?.message || '删除失败', 'error')
    } catch (e: any) {
      toast(e.response?.data?.message || '删除失败', 'error')
    }
  })
}

onMounted(load)
</script>