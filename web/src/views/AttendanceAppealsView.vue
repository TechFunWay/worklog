<template>
  <div class="page-container animate-fade-in">
    <PageHeader title="考勤申诉" description="工人可提交考勤更正申请，老板或班组长审核后人工修正；不会自动改工资。">
      <template #actions><button type="button" class="btn-brand" @click="openCreate">申请更正</button></template>
    </PageHeader>

    <section class="surface rounded-xl p-2.5 sm:p-4 space-y-2">
      <div class="flex flex-wrap items-center gap-2">
        <SelectMenu v-model="status" :options="statusOptions" class="sm:w-40" @change="load" />
        <span class="text-[11px] text-muted-foreground">共 {{ items.length }} 条</span>
      </div>
      <div v-if="loading" class="py-8 text-center text-xs text-muted-foreground">加载中…</div>
      <div v-else-if="items.length === 0" class="py-8 text-center text-xs text-muted-foreground">暂无申诉记录</div>
      <div v-else class="space-y-2">
        <article v-for="a in items" :key="a.id" class="rounded-xl border border-border p-2.5 sm:p-3">
          <div class="flex flex-wrap items-center justify-between gap-1.5">
            <div class="min-w-0">
              <span class="badge" :class="statusClass(a.status)">{{ statusLabel(a.status) }}</span>
              <span class="ml-1.5 text-xs font-semibold text-foreground">{{ a.worker_name || `工人 #${a.worker_id}` }}</span>
              <span class="ml-1.5 text-[11px] text-muted-foreground">{{ a.date }} {{ a.slot ? `· ${a.slot_label || a.slot}` : '' }}</span>
            </div>
            <span class="text-[10px] text-muted-foreground">{{ a.created_at }}</span>
          </div>
          <div class="mt-1 text-xs text-foreground"><span class="font-semibold">{{ a.category }}</span> · {{ a.content }}</div>
          <div v-if="a.project_name" class="mt-0.5 text-[10px] text-muted-foreground">工地：{{ a.project_name }}</div>
          <div v-if="a.review_note || a.reviewer_name" class="mt-1 rounded-lg bg-muted/50 px-2 py-1 text-[10px] text-muted-foreground">
            审核：{{ a.reviewer_name || '管理员' }} {{ a.review_note || '无备注' }}
          </div>
          <div v-if="canManage && a.status === 'pending'" class="mt-2 flex justify-end gap-1.5">
            <button type="button" class="btn-ghost !px-2.5 !py-1 text-xs !text-red-500" @click="openReview(a, 'reject')">驳回</button>
            <button type="button" class="btn-brand !px-2.5 !py-1 text-xs" @click="openReview(a, 'approve')">通过并人工更正</button>
          </div>
        </article>
      </div>
    </section>

    <Modal v-model="createOpen" title="申请考勤更正" :closable="!saving">
      <div class="space-y-2.5">
        <div v-if="canManage" class="min-w-0">
          <span class="mb-1 block text-[11px] text-muted-foreground">工人</span>
          <SelectMenu v-model="form.worker_id" :options="workerOptions" />
        </div>
        <div class="grid grid-cols-2 gap-2">
          <div><label class="mb-1 block text-[11px] text-muted-foreground">日期</label><input v-model="form.date" type="date" class="input-field" /></div>
          <div><label class="mb-1 block text-[11px] text-muted-foreground">场次（可选）</label><SelectMenu v-model="form.slot" :options="slotOptions" /></div>
        </div>
        <div><label class="mb-1 block text-[11px] text-muted-foreground">工地（可选）</label><SelectMenu v-model="form.project_id" :options="projectOptions" /></div>
        <div><label class="mb-1 block text-[11px] text-muted-foreground">申诉类型</label><SelectMenu v-model="form.category" :options="categoryOptions" /></div>
        <div><label class="mb-1 block text-[11px] text-muted-foreground">情况说明</label><textarea v-model="form.content" rows="4" maxlength="500" class="input-field" placeholder="请说明哪一天、哪场次、实际情况与希望如何更正（5~500 字）"></textarea></div>
        <p class="text-[10px] leading-relaxed text-muted-foreground">提交后进入待审核；通过后由老板/班组长人工修正考勤，不会自动生成或扣减工资。</p>
      </div>
      <div class="flex justify-end gap-2"><button type="button" class="btn-ghost" :disabled="saving" @click="createOpen = false">取消</button><button type="button" class="btn-brand" data-modal-submit :disabled="saving" @click="submit">{{ saving ? '提交中…' : '提交申诉' }}</button></div>
    </Modal>

    <Modal v-model="reviewOpen" :title="reviewAction === 'approve' ? '通过申诉' : '驳回申诉'" :closable="!saving">
      <div class="space-y-2">
        <p class="text-xs text-muted-foreground">通过后仍需人工修正考勤；本操作不会自动改工资。</p>
        <textarea v-model="reviewNote" rows="3" maxlength="300" class="input-field" placeholder="审核备注（可选）"></textarea>
      </div>
      <div class="flex justify-end gap-2"><button type="button" class="btn-ghost" :disabled="saving" @click="reviewOpen = false">取消</button><button type="button" class="btn-brand" data-modal-submit :disabled="saving" @click="submitReview">{{ saving ? '提交中…' : '确认' }}</button></div>
    </Modal>

    <Toast :message="toastMsg" :type="toastType" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import PageHeader from '../components/PageHeader.vue'
import SelectMenu from '../components/SelectMenu.vue'
import Modal from '../components/Modal.vue'
import Toast from '../components/Toast.vue'
import { useWorklogStore } from '../stores/worklog'
import { listAttendanceAppeals, createAttendanceAppeal, reviewAttendanceAppeal, getAttendanceAppealSlots, listWorkers, listProjects, type AttendanceAppeal, type Worker, type Project, type AttendanceAppealSlot } from '../api/worklog'
import { todayStr } from '../utils/format'

const store = useWorklogStore()
const canManage = computed(() => store.canManage)
const items = ref<AttendanceAppeal[]>([])
const workers = ref<Worker[]>([])
const projects = ref<Project[]>([])
const photoSlots = ref<AttendanceAppealSlot[]>([])
const loading = ref(false)
const saving = ref(false)
const status = ref('pending')
const createOpen = ref(false)
const reviewOpen = ref(false)
const reviewTarget = ref<AttendanceAppeal | null>(null)
const reviewAction = ref<'approve' | 'reject'>('approve')
const reviewNote = ref('')
const toastMsg = ref('')
const toastType = ref<'success' | 'error'>('success')
const form = reactive({ worker_id: '' as number | '', project_id: '' as number | '', date: todayStr(), slot: '', category: '漏记考勤', content: '' })

const statusOptions = [{ value: 'pending', label: '待审核' }, { value: 'approved', label: '已通过' }, { value: 'rejected', label: '已驳回' }, { value: 'all', label: '全部' }]
const categoryOptions = ['漏记考勤', '错记考勤', '场次错误', '其它'].map(value => ({ value, label: value }))
const slotOptions = computed(() => [
  { value: '', label: '不限/当日' },
  ...(photoSlots.value.length
    ? photoSlots.value.map((s, i) => ({ value: s.id || (i === 0 ? 'morning' : i === 1 ? 'afternoon' : `custom_${i + 1}`), label: s.name }))
    : [{ value: 'morning', label: '早场' }, { value: 'afternoon', label: '午场' }, { value: 'custom', label: '其它场次' }]),
])
const workerOptions = computed(() => [{ value: '', label: '请选择工人' }, ...workers.value.map(w => ({ value: w.id as number, label: w.name }))])
const projectOptions = computed(() => [{ value: '', label: '不限工地' }, ...projects.value.map(p => ({ value: p.id as number, label: p.name }))])

function toast(message: string, type: 'success' | 'error' = 'success') { toastMsg.value = message; toastType.value = type; setTimeout(() => toastMsg.value = '', 3000) }
function statusLabel(status: string) { return status === 'pending' ? '待审核' : status === 'approved' ? '已通过' : '已驳回' }
function statusClass(status: string) { return status === 'pending' ? 'bg-amber-500/15 text-amber-600' : status === 'approved' ? 'bg-emerald-500/15 text-emerald-600' : 'bg-rose-500/15 text-rose-600' }

async function load() {
  loading.value = true
  try {
    const res = await listAttendanceAppeals({ status: status.value === 'all' ? undefined : status.value })
    if (res.data?.code === 0) items.value = res.data.data?.appeals || []
  } catch (e: any) { toast(e.response?.data?.message || '加载失败', 'error') } finally { loading.value = false }
}

async function loadLists() {
  if (!canManage.value) return
  const [ws, ps] = await Promise.allSettled([listWorkers({ status: 'active' }), listProjects({ status: 'active' })])
  if (ws.status === 'fulfilled' && ws.value.data?.code === 0) workers.value = ws.value.data.data || []
  if (ps.status === 'fulfilled' && ps.value.data?.code === 0) projects.value = ps.value.data.data || []
}

async function loadPhotoSlots() {
  try {
    const res = await getAttendanceAppealSlots({ date: form.date, project_id: form.project_id === '' ? undefined : Number(form.project_id), worker_id: canManage.value && form.worker_id !== '' ? Number(form.worker_id) : undefined })
    photoSlots.value = res.data?.code === 0 ? res.data.data?.slots || [] : []
  } catch {
    photoSlots.value = []
  }
}

watch([() => form.date, () => form.project_id, () => form.worker_id], () => { void loadPhotoSlots() })

function openCreate() {
  form.worker_id = ''; form.project_id = ''; form.date = todayStr(); form.slot = ''; form.category = '漏记考勤'; form.content = ''
  createOpen.value = true
  void loadPhotoSlots()
}

async function submit() {
  if (canManage.value && !form.worker_id) return toast('请选择工人', 'error')
  if (!form.date) return toast('请选择日期', 'error')
  if (form.content.trim().length < 5) return toast('情况说明至少 5 个字', 'error')
  saving.value = true
  try {
    const res = await createAttendanceAppeal({ worker_id: canManage.value ? Number(form.worker_id) : undefined, project_id: form.project_id === '' ? null : Number(form.project_id), date: form.date, slot: form.slot || undefined, category: form.category, content: form.content.trim() })
    if (res.data?.code !== 0) throw new Error(res.data?.message || '提交失败')
    createOpen.value = false; toast('申诉已提交'); await load()
  } catch (e: any) { toast(e.response?.data?.message || e.message || '提交失败', 'error') } finally { saving.value = false }
}

function openReview(a: AttendanceAppeal, action: 'approve' | 'reject') { reviewTarget.value = a; reviewAction.value = action; reviewNote.value = ''; reviewOpen.value = true }
async function submitReview() {
  if (!reviewTarget.value) return
  saving.value = true
  try {
    const res = await reviewAttendanceAppeal(reviewTarget.value.id, reviewAction.value, reviewNote.value.trim())
    if (res.data?.code !== 0) throw new Error(res.data?.message || '审核失败')
    reviewOpen.value = false; toast('已处理'); await load()
  } catch (e: any) { toast(e.response?.data?.message || e.message || '审核失败', 'error') } finally { saving.value = false }
}

onMounted(async () => { await store.load(true); await loadLists(); await load() })
</script>