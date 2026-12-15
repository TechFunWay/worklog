<template>
  <div class="page-container animate-fade-in">
    <PageHeader title="计件项目" description="设置每个工种的计件单价，记计件工时自动带出">
      <template #actions>
        <button v-if="isBoss" class="btn-brand" @click="openForm()">添加计件项目</button>
      </template>
    </PageHeader>

    <div class="surface rounded-2xl overflow-hidden">
      <DataList :columns="columns" :rows="items" empty-text="还没有计件项目，如：砌砖（块）、扎钢筋（吨）、贴砖（平方）">
        <template #mobile-title="{ row: p }">
          <div class="flex items-center gap-2">
            <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-violet-400/15 text-base text-violet-500">📦</span>
            <div class="min-w-0">
              <div class="truncate text-sm font-semibold text-foreground">{{ p.name }}</div>
              <div class="text-[11px] text-muted-foreground">{{ p.unit }}</div>
            </div>
          </div>
        </template>
        <template #cell-name="{ row: p }">
          <div class="flex items-center gap-3">
            <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-violet-400/15 text-lg text-violet-500">📦</span>
            <div class="min-w-0">
              <div class="truncate font-semibold text-foreground">{{ p.name }}</div>
              <div v-if="p.note" class="truncate text-[11px] text-muted-foreground">{{ p.note }}</div>
            </div>
          </div>
        </template>
        <template #cell-price="{ row: p }">
          <span class="font-semibold tabular-nums text-foreground">{{ fmtMoney(p.unit_price_cents) }}</span>
        </template>
        <template #cell-unit="{ row: p }">
          <span class="text-muted-foreground">{{ p.unit }}</span>
        </template>
        <template #cell-note="{ row: p }">
          <span class="block max-w-[16rem] truncate text-muted-foreground">{{ p.note || '—' }}</span>
        </template>
        <template #cell-status="{ row: p }">
          <span class="badge" :class="p.status === 'active' ? 'bg-emerald-400/15 text-emerald-600 dark:text-emerald-400' : 'bg-muted text-muted-foreground'">
            {{ p.status === 'active' ? '在用' : '已归档' }}
          </span>
        </template>
        <template #cell-actions="{ row: p }">
          <template v-if="isBoss">
            <button class="btn-ghost !px-2.5 !py-1 text-xs sm:!px-3 sm:!py-2" @click="openForm(p)">编辑</button>
            <button class="btn-ghost !px-2.5 !py-1 text-xs sm:!px-3 sm:!py-2" @click="toggle(p)">{{ p.status === 'active' ? '归档' : '恢复' }}</button>
            <button class="btn-ghost !px-2.5 !py-1 text-xs !text-red-500 sm:!px-3 sm:!py-2" @click="remove(p)">删除</button>
          </template>
        </template>
      </DataList>
    </div>

    <Modal v-model="formOpen" :title="form.id ? '编辑计件项目' : '添加计件项目'">
      <div class="space-y-4">
        <div>
          <label class="text-sm font-medium text-foreground block mb-1.5">名称 *</label>
          <input v-model="form.name" class="input-field" placeholder="如：砌砖" />
        </div>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="text-sm font-medium text-foreground block mb-1.5">计量单位</label>
            <input v-model="form.unit" class="input-field" placeholder="个 / 平方 / 车 / 吨" />
          </div>
          <div>
            <label class="text-sm font-medium text-foreground block mb-1.5">单价（元）*</label>
            <input v-model="priceInput" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="0.00" />
          </div>
        </div>
        <div>
          <label class="text-sm font-medium text-foreground block mb-1.5">备注</label>
          <input v-model="form.note" class="input-field" placeholder="选填" />
        </div>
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
import { useWorklogStore } from '../stores/worklog'
import { computed, ref, onMounted } from 'vue'
import PageHeader from '../components/PageHeader.vue'
import DataList from '../components/DataList.vue'
import type { ListColumn } from '../components/dataList'
import Modal from '../components/Modal.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Toast from '../components/Toast.vue'
import { listPieceItems, createPieceItem, updatePieceItem, deletePieceItem, type PieceItem } from '../api/worklog'
import { fmtMoney, yuanToCents, centsToYuanInput } from '../utils/format'

const store = useWorklogStore()
const isBoss = computed(() => store.isBoss)

const items = ref<PieceItem[]>([])
// 桌面表格列；手机卡片展示名称、单价与单位，备注只在桌面出现。
const columns: ListColumn[] = [
  { key: 'name', label: '项目', role: 'title', mobile: 'hide' },
  { key: 'price', label: '单价', metric: true },
  { key: 'unit', label: '单位' },
  { key: 'note', label: '备注', mobile: 'hide' },
  { key: 'status', label: '状态', role: 'status', width: '96px' },
  { key: 'actions', label: '操作', role: 'actions', width: '200px' },
]
const formOpen = ref(false)
const saving = ref(false)
const toastMsg = ref('')
const toastType = ref<'success' | 'error'>('success')
const form = ref<PieceItem>({ name: '' })
const priceInput = ref('')

async function load() {
  try {
    const res = await listPieceItems()
    if (res.data?.code === 0) items.value = res.data.data
  } catch {}
}

function openForm(p?: PieceItem) {
  form.value = p ? { ...p } : { name: '', unit: '个', status: 'active' }
  priceInput.value = centsToYuanInput(p?.unit_price_cents)
  formOpen.value = true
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

async function save() {
  if (!form.value.name.trim()) return toast('请填写名称', 'error')
  const cents = priceInput.value.trim() ? yuanToCents(priceInput.value) : null
  if (cents === null || cents <= 0) return toast('请填写大于 0 的单价', 'error')
  saving.value = true
  const payload = { ...form.value, unit_price_cents: cents }
  try {
    if (payload.id) await updatePieceItem(payload.id, payload)
    else await createPieceItem(payload)
    toast('保存成功')
    formOpen.value = false
    await load()
  } catch (e: any) {
    toast(e.response?.data?.message || '保存失败', 'error')
  } finally {
    saving.value = false
  }
}

async function toggle(p: PieceItem) {
  try {
    await updatePieceItem(p.id!, { ...p, status: p.status === 'active' ? 'archived' : 'active' })
    await load()
  } catch (e: any) {
    toast(e.response?.data?.message || '操作失败', 'error')
  }
}

function remove(p: PieceItem) {
  askConfirm('删除计件项目', `确定删除计件项目「${p.name}」？`, async () => {
    try {
      await deletePieceItem(p.id!)
      toast('已删除')
      await load()
    } catch (e: any) {
      toast(e.response?.data?.message || '删除失败', 'error')
    }
  }, '删除')
}

onMounted(load)
</script>
