<template>
  <div class="page-container animate-fade-in">
    <PageHeader title="工人管理" description="日薪 / 时薪 / 默认补贴设置后，记工时自动带出">
      <template #actions>
        <button class="btn-brand" @click="openForm()">
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4"/></svg>
          添加工人
        </button>
      </template>
    </PageHeader>

    <div class="surface rounded-2xl overflow-hidden">
      <DataList :columns="columns" :rows="workers" empty-text="还没有工人，点右上角「添加工人」">
        <template #mobile-title="{ row: w }">
          <div class="flex items-center gap-2">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-brand-gradient text-sm font-bold text-white">{{ w.name.charAt(0) }}</div>
            <div class="min-w-0">
              <div class="flex items-center gap-1.5">
                <span class="truncate text-sm font-semibold text-foreground">{{ w.name }}</span>
                <span v-if="w.worker_no" class="badge bg-brand-500/10 text-brand-600 dark:text-brand-400 !px-1.5 !py-0 text-[10px]">{{ w.worker_no }}</span>
              </div>
              <div class="text-[11px] text-muted-foreground">{{ w.phone || '未填电话' }}</div>
            </div>
          </div>
        </template>
        <template #cell-name="{ row: w }">
          <div class="flex items-center gap-3">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-brand-gradient text-sm font-bold text-white sm:h-11 sm:w-11 sm:text-base">{{ w.name.charAt(0) }}</div>
            <div class="min-w-0">
              <div class="flex items-center gap-1.5">
                <span class="truncate text-[15px] font-semibold text-foreground sm:text-base">{{ w.name }}</span>
                <span v-if="w.worker_no" class="badge bg-brand-500/10 text-brand-600 dark:text-brand-400 !px-1.5 !py-0 text-[10px]">{{ w.worker_no }}</span>
              </div>
              <div v-if="w.status === 'archived'" class="text-[11px] text-muted-foreground">已归档</div>
            </div>
          </div>
        </template>
        <template #cell-phone="{ row: w }">
          <span class="text-muted-foreground">{{ w.phone || '—' }}</span>
        </template>
        <template #cell-wage="{ row: w, mobile }">
          <div class="min-w-0">
            <div class="font-semibold text-foreground">
              <template v-if="w.monthly_wage_cents">月薪 {{ fmtMoney(w.monthly_wage_cents) }}<span v-if="!mobile" class="font-normal text-muted-foreground">（按当月天数折算日薪）</span></template>
              <template v-else-if="mobile">日 {{ fmtMoney(w.daily_wage_cents) }} · 时 {{ fmtMoney(w.hourly_wage_cents) }}</template>
              <template v-else>日薪 {{ fmtMoney(w.daily_wage_cents) }} · 时薪 {{ fmtMoney(w.hourly_wage_cents) }}</template>
            </div>
            <div v-if="w.subsidy_cents" class="text-[11px] text-muted-foreground">补贴 {{ fmtMoney(w.subsidy_cents) }}<span v-if="!mobile">/出勤日</span></div>
          </div>
        </template>
        <template #cell-note="{ row: w }">
          <span class="block max-w-[16rem] truncate text-muted-foreground">{{ w.note || '—' }}</span>
        </template>
        <template #cell-status="{ row: w }">
          <span class="badge" :class="w.status === 'active' ? 'bg-emerald-400/15 text-emerald-600 dark:text-emerald-400' : 'bg-muted text-muted-foreground'">
            {{ w.status === 'active' ? '在工' : '已归档' }}
          </span>
        </template>
        <template #cell-actions="{ row: w }">
          <button class="btn-ghost !px-2.5 !py-1 text-xs sm:!px-3 sm:!py-2" @click="openForm(w)">编辑</button>
          <button class="btn-ghost !px-2.5 !py-1 text-xs sm:!px-3 sm:!py-2" @click="toggleStatus(w)">{{ w.status === 'active' ? '归档' : '恢复' }}</button>
          <button v-if="w.status !== 'active'" class="btn-ghost !px-2.5 !py-1 text-xs !text-red-500 sm:!px-3 sm:!py-2" @click="remove(w)">删除</button>
        </template>
      </DataList>
    </div>

    <Modal v-model="formOpen" :title="form.id ? '编辑工人' : '添加工人'">
      <div class="space-y-4">
        <div>
          <label class="text-sm font-medium text-foreground block mb-1.5">姓名 *</label>
          <input v-model="form.name" class="input-field" placeholder="工人姓名" />
        </div>
        <!-- 工资单价：规整 2×2 网格，每行两个字段；四格标签/输入框样式完全一致，
             同一行的标签与输入框严格水平对齐。月薪说明留在自己格子里，不影响对齐。 -->
        <div class="grid grid-cols-2 gap-x-3 gap-y-3">
          <div class="flex flex-col">
            <label class="mb-1 block text-xs font-medium text-foreground">月薪（元）</label>
            <input v-model="monthlyInput" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 10000" />
            <p class="mt-1 text-[11px] leading-snug text-muted-foreground">填了月薪的点工按当月天数自动折算日薪</p>
          </div>
          <div class="flex flex-col">
            <label class="mb-1 block text-xs font-medium text-foreground">日薪（元）</label>
            <input v-model="dailyInput" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="0.00" />
          </div>
          <div class="flex flex-col">
            <label class="mb-1 block text-xs font-medium text-foreground">时薪（元）</label>
            <input v-model="hourlyInput" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="0.00" />
          </div>
          <div class="flex flex-col">
            <label class="mb-1 block text-xs font-medium text-foreground">默认补贴（元/出勤日）</label>
            <input v-model="subsidyInput" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 15" />
          </div>
        </div>
        <div>
          <label class="text-sm font-medium text-foreground block mb-1.5">电话</label>
          <input v-model="form.phone" class="input-field" placeholder="选填" />
        </div>
        <div>
          <label class="text-sm font-medium text-foreground block mb-1.5">工号</label>
          <input v-model="workerNoInput" class="input-field" placeholder="选填，如 W02；同姓名工人靠它区分" maxlength="20" />
        </div>
        <div>
          <label class="text-sm font-medium text-foreground block mb-1.5">备注</label>
          <input v-model="form.note" class="input-field" placeholder="选填" />
        </div>
        <!-- 敏感信息：只有老板能填能看；不填不影响任何功能 -->
        <template v-if="isBoss">
          <div class="rounded-xl border border-amber-400/40 bg-amber-400/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300 leading-relaxed">
            身份证与银行卡属敏感信息：加密保存在你自己的 NAS 上，列表只显示掩码，仅你可查看与导出。均选填。
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div>
              <label class="text-sm font-medium text-foreground block mb-1.5">身份证号</label>
              <input v-model="idCardInput" class="input-field" placeholder="选填，18 位" maxlength="18" />
            </div>
            <div>
              <label class="text-sm font-medium text-foreground block mb-1.5">开户行</label>
              <input v-model="bankNameInput" class="input-field" placeholder="选填，如 工商银行" maxlength="30" />
            </div>
          </div>
          <div>
            <label class="text-sm font-medium text-foreground block mb-1.5">银行卡号</label>
            <input v-model="bankCardInput" class="input-field tabular-nums" placeholder="选填，12-19 位，用于导出工资表代发" maxlength="25" />
          </div>
        </template>
        <div class="flex gap-3">
          <button type="button" class="btn-ghost min-h-11 flex-1" @click="closeForm">取消</button>
          <button type="button" class="btn-brand min-h-11 flex-1" :disabled="saving" @click="save">保存</button>
        </div>
      </div>
    </Modal>

    <ConfirmDialog v-model="confirmOpen" :title="confirmTitle" :message="confirmMessage" :confirm-text="confirmText" confirm-type="danger" @confirm="confirmAction()" />
    <Toast :message="toastMsg" :type="toastType" />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import PageHeader from '../components/PageHeader.vue'
import DataList from '../components/DataList.vue'
import type { ListColumn } from '../components/dataList'
import Modal from '../components/Modal.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Toast from '../components/Toast.vue'
import { listWorkers, createWorker, updateWorker, deleteWorker, getWorkerPII, MAX_SUBSIDY_CENTS, type Worker } from '../api/worklog'
import { useWorklogStore } from '../stores/worklog'
import { fmtMoney, yuanToCents, centsToYuanInput } from '../utils/format'

const workers = ref<Worker[]>([])
// 桌面表格列；手机卡片自动取 title/status/actions，其余列进信息区。
const columns: ListColumn[] = [
  { key: 'name', label: '工人', role: 'title', mobile: 'hide' },
  { key: 'phone', label: '电话', width: '150px' },
  { key: 'wage', label: '薪资' },
  { key: 'note', label: '备注', mobile: 'hide' },
  { key: 'status', label: '状态', role: 'status', width: '96px' },
  { key: 'actions', label: '操作', role: 'actions', width: '210px' },
]
const formOpen = ref(false)
const saving = ref(false)
const toastMsg = ref('')
const toastType = ref<'success' | 'error'>('success')
const form = ref<Worker>({ name: '' })
const dailyInput = ref('')
const hourlyInput = ref('')
const monthlyInput = ref('')
// 档案级默认补贴（元/出勤日）：记工满 1 个工时自动带出的那一层
const subsidyInput = ref('')
// 工号与敏感信息（选填）。身份证/银行卡只有老板能填能看，列表只回掩码。
const workerNoInput = ref('')
const idCardInput = ref('')
const bankCardInput = ref('')
const bankNameInput = ref('')
const store = useWorklogStore()
const isBoss = computed(() => store.isBoss)

async function load() {
  try {
    const res = await listWorkers()
    if (res.data?.code === 0) workers.value = res.data.data
  } catch {}
}

async function openForm(w?: Worker) {
  form.value = w ? { ...w } : { name: '', status: 'active' }
  dailyInput.value = centsToYuanInput(w?.daily_wage_cents)
  hourlyInput.value = centsToYuanInput(w?.hourly_wage_cents)
  monthlyInput.value = centsToYuanInput(w?.monthly_wage_cents)
  subsidyInput.value = centsToYuanInput(w?.subsidy_cents)
  workerNoInput.value = w?.worker_no || ''
  idCardInput.value = ''
  bankCardInput.value = ''
  bankNameInput.value = w?.bank_name || ''
  formOpen.value = true
  // 编辑时回填敏感信息明文（仅老板；列表接口只给掩码）
  if (w?.id && isBoss.value) {
    try {
      const res = await getWorkerPII(w.id)
      if (res.data?.code === 0 && res.data.data) {
        idCardInput.value = res.data.data.id_card || ''
        bankCardInput.value = res.data.data.bank_card || ''
        bankNameInput.value = res.data.data.bank_name || ''
        workerNoInput.value = res.data.data.worker_no || workerNoInput.value
      }
    } catch {}
  }
}

// 取消：只关闭弹窗，不提交表单。
// 与右上角 X 保持一致——保存中 X 仍可关，这里也不该把用户堵在弹窗里；
// 保存请求会自行结束（save() 的 finally 会把 saving 复位），关掉弹窗不影响结果。
function closeForm() {
  formOpen.value = false
}

function toast(msg: string, type: 'success' | 'error' = 'success') {
  toastMsg.value = msg
  toastType.value = type
  setTimeout(() => (toastMsg.value = ''), 3000)
}

// 通用确认弹窗（替代原生 confirm）
const confirmOpen = ref(false)
const confirmTitle = ref('')
const confirmMessage = ref('')
const confirmText = ref('确认')
const confirmAction = ref<() => void | Promise<void>>(() => {})
function askConfirm(title: string, message: string, action: () => void | Promise<void>, text = '确认') {
  confirmTitle.value = title
  confirmMessage.value = message
  confirmText.value = text
  confirmAction.value = action
  confirmOpen.value = true
}

function parseCents(input: string): number | null {
  if (!input.trim()) return 0
  return yuanToCents(input)
}

async function save() {
  if (!form.value.name.trim()) return toast('请填写姓名', 'error')
  const daily = parseCents(dailyInput.value)
  const hourly = parseCents(hourlyInput.value)
  const monthly = parseCents(monthlyInput.value)
  const subsidy = parseCents(subsidyInput.value)
  if (daily === null || hourly === null || monthly === null || subsidy === null) return toast('薪资与补贴请填非负数字（最多两位小数）', 'error')
  if (subsidy > MAX_SUBSIDY_CENTS) return toast('默认补贴过大，上限 100 万元', 'error')
  saving.value = true
  const payload: Worker = {
    ...form.value,
    daily_wage_cents: daily, hourly_wage_cents: hourly, monthly_wage_cents: monthly, subsidy_cents: subsidy,
    worker_no: workerNoInput.value.trim(),
    bank_name: bankNameInput.value.trim(),
  }
  // 敏感信息只在老板编辑时上行（非老板页面没有这两个输入框，避免误清空）
  if (isBoss.value) {
    payload.id_card = idCardInput.value.trim()
    payload.bank_card = bankCardInput.value.trim()
  }
  try {
    if (payload.id) await updateWorker(payload.id, payload)
    else await createWorker(payload)
    toast('保存成功')
    formOpen.value = false
    await load()
  } catch (e: any) {
    toast(e.response?.data?.message || '保存失败', 'error')
  } finally {
    saving.value = false
  }
}

async function toggleStatus(w: Worker) {
  try {
    await updateWorker(w.id!, { ...w, status: w.status === 'active' ? 'archived' : 'active' })
    await load()
  } catch (e: any) {
    toast(e.response?.data?.message || '操作失败', 'error')
  }
}

function remove(w: Worker) {
  askConfirm('删除工人', `确定删除工人「${w.name}」？`, async () => {
    try {
      await deleteWorker(w.id!)
      toast('已删除')
      await load()
    } catch (e: any) {
      toast(e.response?.data?.message || '删除失败', 'error')
    }
  }, '删除')
}

onMounted(load)
</script>
