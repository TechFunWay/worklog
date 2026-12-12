<template>
  <div class="page-container animate-fade-in">
    <PageHeader title="拍照考勤" description="班组长拍一张集体照，本地识别人脸后一次确认；工人无需安装应用" />

    <div v-if="!store.canManage" class="surface rounded-2xl p-6 text-center text-sm text-muted-foreground">
      仅老板或班组长可以使用拍照考勤。
    </div>

    <template v-else>
      <!-- 首次使用同意：人脸信息只留在本机浏览器 -->
      <section v-if="!consent && !manualOnly" class="surface rounded-2xl p-4 sm:p-6 space-y-3">
        <h2 class="text-base font-bold text-foreground">人脸信息仅保存在本机</h2>
        <p class="text-xs leading-relaxed text-muted-foreground">
          照片与人脸模板只在当前手机浏览器内处理和保存，不会上传服务器，也不会上传第三方。服务器只保存最终确认的考勤名单。清除浏览器数据会删除人脸模板，需要重新建档。
        </p>
        <p class="text-xs leading-relaxed text-muted-foreground">
          人脸识别可能受遮挡、逆光、安全帽和相似脸影响。请先取得工人单独同意，并始终保留人工勾选与申诉入口。
        </p>
        <label class="flex items-start gap-2 text-xs text-foreground">
          <input v-model="consentChecked" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0" />
          <span>我已向工人说明用途、保存位置和删除方式，并取得单独同意。</span>
        </label>
        <button type="button" class="btn-brand min-h-11 w-full" :disabled="!consentChecked" @click="acceptConsent">同意并开始</button>
        <button type="button" class="btn-ghost min-h-11 w-full" @click="enterManualOnly">仅手动记考勤（不启用人脸）</button>
      </section>

      <template v-else>
        <!-- 场次信息 -->
        <section class="surface rounded-2xl p-3 sm:p-4 space-y-2.5">
          <div class="grid grid-cols-2 gap-2">
            <div>
              <label for="photo-date" class="mb-1 block text-[11px] font-medium text-foreground">日期</label>
              <input id="photo-date" v-model="date" type="date" class="input-field !py-2 text-base sm:text-sm" />
            </div>
            <div>
              <label class="mb-1 block text-[11px] font-medium text-foreground">场次</label>
              <SelectMenu v-model="slot" :options="slotOptions" class="w-full" />
            </div>
          </div>
          <div>
            <label class="mb-1 block text-[11px] font-medium text-foreground">工地</label>
            <SelectMenu v-model="projectId" :options="projectOptions" class="w-full" @change="loadSessions" />
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground">
            <span>本机已建档 {{ templateCount }} 份样本 · {{ templatedWorkerCount }} 名工人</span>
            <button v-if="consent" type="button" class="btn-ghost !px-2.5 !py-1.5 text-xs" @click="manageOpen = !manageOpen">管理工人样本</button>
          </div>
        </section>

        <!-- 拍照/选图 -->
        <section v-if="consent" class="surface rounded-2xl p-3 sm:p-4 space-y-3">
          <div class="grid grid-cols-2 gap-2">
            <button type="button" class="btn-brand !px-3 !py-2 inline-flex min-h-9 flex-row items-center justify-center gap-1 text-[13px]" :disabled="recognizing || loadingModel" @click="groupCamera?.click()">
              <span class="text-sm leading-none" aria-hidden="true">📷</span>
              <span class="truncate">{{ recognizing ? '识别中…' : '拍集体照' }}</span>
            </button>
            <button type="button" class="btn-ghost !px-3 !py-2 inline-flex min-h-9 flex-row items-center justify-center gap-1 text-[13px]" :disabled="recognizing || loadingModel" @click="groupAlbum?.click()">
              <span class="text-sm leading-none" aria-hidden="true">🖼️</span>
              <span class="truncate">从相册选择</span>
            </button>
          </div>
          <input ref="groupCamera" type="file" accept="image/*" capture="environment" class="hidden" @change="onGroupFile" />
          <input ref="groupAlbum" type="file" accept="image/*" class="hidden" @change="onGroupFile" />
          <p v-if="loadingModel" class="text-xs text-brand-600 dark:text-brand-400" role="status">首次使用正在加载本地识别模型（约 13MB）…</p>
          <p v-else-if="!modelReady" class="text-xs text-muted-foreground">点击拍照后自动加载本地模型；照片不会上传。</p>
          <p v-if="error" class="rounded-xl bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-400" role="alert">{{ error }}</p>
        </section>

        <p v-if="manualOnly" class="rounded-xl bg-brand-500/10 px-3 py-2 text-[11px] text-brand-700 dark:text-brand-300">当前为纯手动考勤：不加载人脸模型、不读取或保存人脸模板。</p>

        <!-- 识别预览 -->
        <section v-if="imageUrl" class="surface rounded-2xl p-3 sm:p-4 space-y-3">
          <div class="flex items-center justify-between gap-2">
            <h2 class="text-sm font-bold text-foreground">识别预览</h2>
            <span class="badge bg-brand-500/10 text-brand-600 dark:text-brand-400">识别到 {{ faces.length }} 张脸</span>
          </div>
          <div class="relative overflow-hidden rounded-xl border border-border bg-black">
            <img :src="imageUrl" alt="本次集体照" class="block w-full h-auto" />
            <div v-for="f in faces" :key="f.index" class="absolute border-2" :class="faceClass(f.index)" :style="faceStyle(f)"></div>
          </div>

          <div v-if="faces.length === 0" class="rounded-xl bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300" role="alert">
            没有识别到清晰的人脸。请让所有人面向镜头、避免遮挡和逆光后重拍；也可以在下方手动勾选工人。
          </div>

          <div v-else class="space-y-1.5">
            <div v-for="f in faces" :key="f.index" class="rounded-xl border border-border p-2">
              <div class="flex items-center gap-2">
                <img :src="f.crop" alt="人脸缩略图" class="h-11 w-11 shrink-0 rounded-lg object-cover" />
                <div class="min-w-0 flex-1">
                  <div class="flex items-center gap-1.5">
                    <span class="truncate text-xs font-semibold text-foreground">{{ faceLabel(f.index) }}</span>
                    <span class="badge !px-1.5 !py-0 text-[10px]" :class="faceBadgeClass(f.index)">{{ faceStatus(f.index) }}</span>
                  </div>
                  <div class="mt-0.5 text-[10px] text-muted-foreground">检测 {{ Math.round(f.detectionScore * 100) }}% · 人脸宽 {{ Math.round(f.box.width) }}px</div>
                </div>
              </div>
              <div class="mt-1.5">
                <SelectMenu v-model="assignments[f.index]" :options="workerOptions" placeholder="选择这名工人" class="w-full" @change="onAssign(f.index)" />
              </div>
            </div>
          </div>

        </section>

        <section v-if="consent || manualOnly" class="surface rounded-2xl p-3 sm:p-4 space-y-2">
          <details v-if="manualOnly || photoParams.allow_manual_fallback" class="rounded-xl border border-border p-2.5">
            <summary class="cursor-pointer text-xs font-semibold text-foreground">识别不可用？手动勾选工人</summary>
            <div class="mt-2 grid grid-cols-2 gap-1.5">
              <label v-for="w in workers" :key="w.id" class="flex min-w-0 items-center gap-1.5 rounded-lg px-2 py-1.5 text-xs hover:bg-muted">
                <input v-model="manualIds" type="checkbox" :value="w.id" class="h-4 w-4 shrink-0" />
                <span class="truncate">{{ workerLabel(w) }}</span>
              </label>
            </div>
          </details>
          <div class="grid grid-cols-2 gap-2">
            <button v-if="imageUrl" type="button" class="btn-ghost min-h-11" :disabled="recognizing || submitting" @click="resetPreview()">重拍</button>
            <button v-else type="button" class="btn-ghost min-h-11" @click="loadPhotoRule">重试规则加载</button>
            <button type="button" class="btn-brand min-h-11" :disabled="!canConfirm" @click="confirmAttendance">
              {{ submitting ? '保存中…' : `确认记考勤（${confirmedWorkerIds.length} 人）` }}
            </button>
          </div>
          <p class="text-[10px] leading-relaxed text-muted-foreground">确认后只保存工人出勤名单，不自动生成工资或记工记录。</p>
        </section>

        <!-- 工人样本管理 -->
        <section v-if="manageOpen && consent" class="surface rounded-2xl p-3 sm:p-4 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <h2 class="text-sm font-bold text-foreground">工人人脸样本</h2>
            <button type="button" class="btn-ghost !px-2.5 !py-1.5 text-xs text-rose-600" @click="askClearTemplates">清空本机样本</button>
          </div>
          <p class="text-[10px] leading-relaxed text-muted-foreground">建议每人补拍 2~3 张不同角度的正脸样本。样本只存在当前浏览器，换手机需要重新建档。</p>
          <div class="space-y-1.5">
            <div v-for="w in workers" :key="w.id" class="flex items-center gap-2 rounded-xl border border-border p-2">
              <div class="min-w-0 flex-1">
                <div class="truncate text-xs font-semibold text-foreground">{{ workerLabel(w) }}</div>
                <div class="text-[10px] text-muted-foreground">{{ sampleCount(w.id || 0) }} 份样本</div>
              </div>
              <button type="button" class="btn-ghost !px-2.5 !py-1.5 text-xs" :disabled="sampleBusy" @click="captureSample(w)">拍脸</button>
              <button v-if="sampleCount(w.id || 0) > 0" type="button" class="btn-ghost !px-2.5 !py-1.5 text-xs text-rose-600" @click="removeSamples(w)">删除</button>
            </div>
          </div>
          <input ref="sampleInput" type="file" accept="image/*" capture="user" class="hidden" @change="onSampleFile" />
        </section>

        <!-- 当日场次记录 -->
        <section class="surface rounded-2xl p-3 sm:p-4 space-y-2">
          <h2 class="text-sm font-bold text-foreground">当日拍照考勤</h2>
          <div v-if="sessions.length === 0" class="py-3 text-center text-xs text-muted-foreground">当天还没有确认的拍照考勤</div>
          <div v-for="s in sessions" :key="s.id" class="flex items-center gap-2 rounded-xl border border-border p-2">
            <div class="min-w-0 flex-1">
              <div class="text-xs font-semibold text-foreground">{{ s.slot_label || slotLabel(s.slot) }} · {{ s.entries?.length || 0 }} 人</div>
              <div class="text-[10px] text-muted-foreground">{{ s.status === 'revoked' ? '已撤回' : '已确认' }} · {{ s.created_at }}</div>
            </div>
            <button v-if="s.status !== 'revoked'" type="button" class="btn-ghost !px-2.5 !py-1.5 text-xs text-rose-600" @click="askRevoke(s)">撤回</button>
          </div>
        </section>
      </template>
    </template>

    <Toast :message="toastMsg" :type="toastType" />
    <ConfirmDialog v-model="confirmOpen" :title="confirmTitle" :message="confirmMessage" confirm-text="确定" confirm-type="danger" @confirm="confirmAction()" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import PageHeader from '../components/PageHeader.vue'
import SelectMenu from '../components/SelectMenu.vue'
import Toast from '../components/Toast.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useWorklogStore } from '../stores/worklog'
import {
  listWorkers, listProjects, listPhotoAttendanceSessions, confirmPhotoAttendance, revokePhotoAttendanceSession,
  type Worker, type Project, type PhotoAttendanceSession,
} from '../api/worklog'
import { todayStr } from '../utils/format'
import { resolveRule, type BusinessRule, type PhotoAttendanceParams } from '../api/rules'
import { readLastProjectFilter, saveLastProjectFilter } from '../utils/project-filter'
import {
  FACE_MODEL_KEY, loadFaceApi, fileToCanvas, detectFaces, matchFace, shouldAutoAssignFace, listFaceTemplates, saveFaceTemplate,
  deleteFaceTemplatesForWorker, clearFaceTemplates, type FaceTemplate, type DetectedFace, type FaceMatch,
} from '../utils/face-recognition'

const store = useWorklogStore()
const accountNamespace = computed(() => String(store.me?.uid || 'legacy'))
const consentKey = computed(() => `worklog.face_consent_v1.${accountNamespace.value}`)

const workers = ref<Worker[]>([])
const projects = ref<Project[]>([])
const date = ref(todayStr())
const slot = ref<string>(new Date().getHours() < 12 ? 'morning' : 'afternoon')
const projectId = ref<number | ''>('')
const consent = ref(false)
const manualOnly = ref(false)
const consentChecked = ref(false)
const templates = ref<FaceTemplate[]>([])
const activeTemplates = computed(() => {
  const ids = new Set(workers.value.map(w => w.id).filter((id): id is number => typeof id === 'number'))
  return templates.value.filter(t => ids.has(t.workerId))
})
const faceMatches = computed<Record<number, FaceMatch>>(() => {
  const out: Record<number, FaceMatch> = {}
  for (const face of faces.value) {
    out[face.index] = matchFace(face.descriptor, activeTemplates.value, { high: photoParams.value.high_confidence_distance, review: photoParams.value.review_distance })
  }
  return out
})
const modelReady = ref(false)
const loadingModel = ref(false)
const recognizing = ref(false)
const imageUrl = ref('')
const imageSize = ref({ width: 1, height: 1 })
const faces = ref<DetectedFace[]>([])
const assignments = ref<Record<number, number | ''>>({})
const manualIds = ref<number[]>([])
const submitting = ref(false)
const error = ref('')
const toastMsg = ref('')
const toastType = ref<'success' | 'error'>('success')
const sessions = ref<PhotoAttendanceSession[]>([])
const photoRule = ref<BusinessRule | null>(null)
const photoRuleError = ref(false)
const manageOpen = ref(false)
const sampleBusy = ref(false)
const sampleWorkerId = ref<number | null>(null)
const groupCamera = ref<HTMLInputElement | null>(null)
const groupAlbum = ref<HTMLInputElement | null>(null)
const sampleInput = ref<HTMLInputElement | null>(null)
const confirmOpen = ref(false)
const confirmTitle = ref('确认操作')
const confirmMessage = ref('')
const confirmAction = ref<() => void | Promise<void>>(() => {})
const sessionKey = ref(newKey())
const savingTemplateFaces = new Set<number>()

const photoParams = computed<PhotoAttendanceParams>(() => (photoRule.value?.params as PhotoAttendanceParams) || {
  slots: [{ id: 'morning', name: '早场', start_time: '07:00', end_time: '09:00' }, { id: 'afternoon', name: '午场', start_time: '13:00', end_time: '15:00' }],
  high_confidence_distance: 0.45,
  review_distance: 0.6,
  require_manual_review: true,
  allow_manual_fallback: true,
})
const slotOptions = computed(() => {
  const slots = photoParams.value.slots || []
  return slots.map((s, i) => ({ value: s.id || (i === 0 ? 'morning' : i === 1 ? 'afternoon' : `custom_${i + 1}`), label: `${s.name} ${s.start_time}` }))
})
const projectOptions = computed(() => [
  { value: '', label: '不分工地' },
  ...projects.value.filter(p => typeof p.id === 'number').map(p => ({ value: p.id as number, label: p.name })),
])
const workerOptions = computed(() => [
  { value: '', label: '不选择' },
  ...workers.value.filter(w => typeof w.id === 'number').map(w => ({ value: w.id as number, label: workerLabel(w) })),
])
const templateCount = computed(() => templates.value.length)
const templatedWorkerCount = computed(() => new Set(templates.value.map(t => t.workerId)).size)
const confirmedWorkerIds = computed(() => {
  const set = new Set<number>()
  for (const value of Object.values(assignments.value)) if (typeof value === 'number' && value > 0) set.add(value)
  for (const id of manualIds.value) if (id > 0) set.add(id)
  return [...set]
})
const canConfirm = computed(() => (consent.value || manualOnly.value) && faces.value.length + manualIds.value.length > 0 && confirmedWorkerIds.value.length > 0 && !submitting.value && !photoRuleError.value)

function newKey() {
  return typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `photo-${Date.now()}-${Math.random().toString(36).slice(2)}`
}

function workerLabel(w: Worker) {
  return w.worker_no ? `${w.name}（${w.worker_no}）` : w.name
}

function slotLabel(value: string) {
  return value === 'morning' ? '早场' : value === 'afternoon' ? '午场' : '其他场次'
}

function sampleCount(workerId: number) {
  return templates.value.filter(t => t.workerId === workerId).length
}

function toast(message: string, type: 'success' | 'error' = 'success') {
  toastMsg.value = message
  toastType.value = type
  setTimeout(() => { toastMsg.value = '' }, 3000)
}

function askConfirm(title: string, message: string, action: () => void | Promise<void>) {
  confirmTitle.value = title
  confirmMessage.value = message
  confirmAction.value = action
  confirmOpen.value = true
}

function enterManualOnly() {
  manualOnly.value = true
}

function acceptConsent() {
  manualOnly.value = false
  consent.value = true
  try { localStorage.setItem(consentKey.value, '1') } catch {}
  void ensureModel()
}

async function ensureModel() {
  if (modelReady.value || loadingModel.value) return
  loadingModel.value = true
  error.value = ''
  try {
    await loadFaceApi()
    modelReady.value = true
  } catch (e: any) {
    error.value = e?.message || '本地识别模型加载失败，可重试或使用手动勾选'
  } finally {
    loadingModel.value = false
  }
}

async function loadLists() {
  try {
    const [ws, ps] = await Promise.all([listWorkers(), listProjects()])
    if (ws.data?.code === 0) workers.value = (ws.data.data || []).filter((w: Worker) => w.status !== 'archived')
    if (ps.data?.code === 0) projects.value = ps.data.data || []
    if (consent.value) templates.value = await listFaceTemplates(accountNamespace.value)
    const last = readLastProjectFilter()
    if (typeof last === 'number' && projects.value.some(p => p.id === last)) projectId.value = last
  } catch (e: any) {
    error.value = e?.response?.data?.message || e?.message || '加载工人和工地失败'
  }
}

async function loadPhotoRule() {
  try {
    const res = await resolveRule({ rule_type: 'photo_attendance', date: date.value, project_id: projectId.value === '' ? undefined : projectId.value })
    if (res.data?.code !== 0) throw new Error(res.data?.message || '规则加载失败')
    photoRule.value = res.data.data?.rule || null
    photoRuleError.value = false
  } catch {
    photoRule.value = null
    photoRuleError.value = true
    error.value = '拍照考勤规则加载失败，请检查网络后重试；当前不能确认考勤。'
  }
}

async function loadSessions() {
  try {
    const res = await listPhotoAttendanceSessions({ date: date.value, project_id: projectId.value === '' ? 'none' : projectId.value })
    if (res.data?.code === 0) sessions.value = res.data.data?.sessions || []
  } catch {}
}

async function onGroupFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  error.value = ''
  resetPreview(false)
  recognizing.value = true
  try {
    await ensureModel()
    if (!modelReady.value) throw new Error('本地识别模型尚未就绪')
    const canvas = await fileToCanvas(file)
    imageSize.value = { width: canvas.width, height: canvas.height }
    imageUrl.value = canvas.toDataURL('image/jpeg', 0.9)
    faces.value = await detectFaces(canvas)
    for (const face of faces.value) {
      const match = matchFace(face.descriptor, activeTemplates.value, { high: photoParams.value.high_confidence_distance, review: photoParams.value.review_distance })
      if (match.workerId && shouldAutoAssignFace(match.level, photoParams.value.require_manual_review)) assignments.value[face.index] = match.workerId
    }
    if (faces.value.length === 0) error.value = '没有识别到清晰的人脸，请重拍或使用手动勾选。'
  } catch (e: any) {
    error.value = e?.message || '识别失败，请重拍或使用手动勾选。'
  } finally {
    recognizing.value = false
  }
}

function faceClass(index: number) {
  const workerId = assignments.value[index]
  if (!workerId) return 'border-amber-400'
  const match = faceMatches.value[index]
  if (match.workerId !== workerId) return 'border-brand-400'
  return match.level === 'high' ? 'border-emerald-400' : 'border-brand-400'
}

function faceBadgeClass(index: number) {
  const workerId = assignments.value[index]
  if (!workerId) return 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
  const match = faceMatches.value[index]
  if (match.workerId !== workerId) return 'bg-brand-500/15 text-brand-700 dark:text-brand-300'
  return match.level === 'high' ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300' : 'bg-brand-500/15 text-brand-700 dark:text-brand-300'
}

function faceStatus(index: number) {
  const workerId = assignments.value[index]
  if (!workerId) return '待核对'
  const match = faceMatches.value[index]
  if (match.workerId !== workerId) return '手动选择'
  return match.level === 'high' ? '已匹配' : '请复核'
}

function faceLabel(index: number) {
  const id = assignments.value[index]
  const worker = workers.value.find(w => w.id === id)
  return worker ? workerLabel(worker) : `人脸 ${index + 1}`
}

function faceStyle(face: DetectedFace) {
  return {
    left: `${face.box.x / imageSize.value.width * 100}%`,
    top: `${face.box.y / imageSize.value.height * 100}%`,
    width: `${face.box.width / imageSize.value.width * 100}%`,
    height: `${face.box.height / imageSize.value.height * 100}%`,
  }
}

async function maybeSaveTemplate(index: number) {
  if (savingTemplateFaces.has(index)) return
  const workerId = assignments.value[index]
  const face = faces.value.find(f => f.index === index)
  if (!workerId || !face || sampleCount(workerId) > 0) return
  if (face.detectionScore < 0.7 || face.box.width < 80) return
  const worker = workers.value.find(w => w.id === workerId)
  if (!worker) return
  savingTemplateFaces.add(index)
  try {
    await saveFaceTemplate({ workerId, workerName: worker.name, descriptor: face.descriptor, modelKey: FACE_MODEL_KEY }, accountNamespace.value)
    templates.value = await listFaceTemplates(accountNamespace.value)
    toast(`已为 ${worker.name} 保存第一份人脸样本`)
  } catch (e: any) {
    error.value = `保存人脸样本失败：${e?.message || '未知错误'}`
  } finally {
    savingTemplateFaces.delete(index)
  }
}

async function onAssign(index: number) {
  await nextTick()
  await maybeSaveTemplate(index)
}

watch(assignments, () => {
  for (const face of faces.value) void maybeSaveTemplate(face.index)
}, { deep: true, flush: 'post' })

function resetPreview(clearImage = true) {
  if (clearImage) imageUrl.value = ''
  faces.value = []
  assignments.value = {}
  manualIds.value = []
  sessionKey.value = newKey()
  recognizing.value = false
}

async function confirmAttendance() {
  if (!canConfirm.value) return
  submitting.value = true
  error.value = ''
  try {
    const res = await confirmPhotoAttendance({
      idempotency_key: sessionKey.value,
      date: date.value,
      slot: slot.value,
      project_id: projectId.value === '' ? null : projectId.value,
      worker_ids: confirmedWorkerIds.value,
      note: manualOnly.value ? '手动考勤' : '拍照考勤',
    })
    if (res.data?.code !== 0) throw new Error(res.data?.message || '保存失败')
    if (projectId.value !== '') saveLastProjectFilter(projectId.value)
    toast(`已确认 ${confirmedWorkerIds.value.length} 人考勤`)
    resetPreview()
    await loadSessions()
  } catch (e: any) {
    error.value = e?.response?.data?.message || e?.message || '保存失败，请重试'
  } finally {
    submitting.value = false
  }
}

function captureSample(worker: Worker) {
  if (!consent.value || !worker.id) return
  sampleWorkerId.value = worker.id
  sampleInput.value?.click()
}

async function onSampleFile(event: Event) {
  if (!consent.value) return
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !sampleWorkerId.value) return
  sampleBusy.value = true
  error.value = ''
  try {
    await ensureModel()
    const canvas = await fileToCanvas(file, 1280)
    const detected = await detectFaces(canvas)
    if (detected.length !== 1) throw new Error('请拍一张只包含一名工人的正脸照片')
    const worker = workers.value.find(w => w.id === sampleWorkerId.value)
    if (!worker) throw new Error('工人不存在')
    await saveFaceTemplate({ workerId: worker.id!, workerName: worker.name, descriptor: detected[0].descriptor, modelKey: FACE_MODEL_KEY }, accountNamespace.value)
    templates.value = await listFaceTemplates(accountNamespace.value)
    toast(`已为 ${worker.name} 保存人脸样本`)
  } catch (e: any) {
    error.value = e?.message || '保存样本失败'
  } finally {
    sampleBusy.value = false
    sampleWorkerId.value = null
  }
}

function askClearTemplates() {
  askConfirm('清空本机人脸样本', '清空后所有工人都需要重新拍脸建档，确定继续吗？', async () => {
    await clearFaceTemplates(accountNamespace.value)
    templates.value = []
    toast('本机人脸样本已清空')
  })
}

function removeSamples(worker: Worker) {
  if (!worker.id) return
  askConfirm('删除工人样本', `确定删除 ${worker.name} 在本机的人脸样本吗？`, async () => {
    await deleteFaceTemplatesForWorker(worker.id!, accountNamespace.value)
    templates.value = await listFaceTemplates(accountNamespace.value)
    toast('样本已删除')
  })
}

function askRevoke(session: PhotoAttendanceSession) {
  askConfirm('撤回拍照考勤', '撤回后该场次不再计入考勤，确定继续吗？', async () => {
    try {
      const res = await revokePhotoAttendanceSession(session.id)
      if (res.data?.code !== 0) throw new Error(res.data?.message || '撤回失败')
      toast('已撤回')
      await loadSessions()
    } catch (e: any) {
      toast(e?.response?.data?.message || e?.message || '撤回失败', 'error')
    }
  })
}

onMounted(async () => {
  await store.load(true)
  try { consent.value = localStorage.getItem(consentKey.value) === '1' } catch {}
  if (!store.canManage) return
  await loadLists()
  await loadSessions()
  await loadPhotoRule()
})

watch(slotOptions, (options) => {
  if (options.length && !options.some(o => o.value === slot.value)) slot.value = options[0].value
}, { immediate: true })
watch([date, projectId, slot], () => { sessionKey.value = newKey(); void loadSessions(); void loadPhotoRule() })
</script>