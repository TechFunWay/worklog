// 浏览器本地人脸识别：照片与 128 维描述子不离开设备。
// 服务端只接收班组长最终确认的工人 ID 列表。
import type * as FaceApiTypes from '@vladmandic/face-api'

export const FACE_MODEL_KEY = 'face-api-1.7.15-dlib-resnet34-128-ssd'
const DB_NAME = 'worklog-face-templates'
const DB_VERSION = 1
const STORE = 'templates'

export interface FaceTemplate {
  id?: number
  workerId: number
  workerName: string
  descriptor: number[]
  modelKey: string
  createdAt: number
}

export interface DetectedFace {
  index: number
  descriptor: number[]
  box: { x: number; y: number; width: number; height: number }
  crop: string
  detectionScore: number
}

export interface FaceMatch {
  workerId: number | null
  workerName: string
  distance: number | null
  secondDistance: number | null
  level: 'high' | 'review' | 'unknown'
}

type FaceModule = typeof FaceApiTypes
let faceModule: Promise<FaceModule> | null = null

function modelUrl() {
  return `${import.meta.env.BASE_URL}models/face-api`
}

export async function loadFaceApi(): Promise<FaceModule> {
  if (faceModule) return faceModule
  const loading = (async () => {
    const mod = await import('@vladmandic/face-api')
    const tf = mod.tf as any
    try {
      if (!(await tf.setBackend('webgl'))) throw new Error('webgl unavailable')
    } catch {
      try {
        const wasm = await import('@tensorflow/tfjs-backend-wasm') as any
        wasm.setWasmPaths(`${import.meta.env.BASE_URL}models/tfjs-wasm/`)
        if (!(await tf.setBackend('wasm'))) throw new Error('wasm unavailable')
      } catch {
        if (!(await tf.setBackend('cpu'))) throw new Error('no usable tensorflow backend')
      }
    }
    await tf.ready()
    await Promise.all([
      mod.nets.ssdMobilenetv1.loadFromUri(modelUrl()),
      mod.nets.faceLandmark68Net.loadFromUri(modelUrl()),
      mod.nets.faceRecognitionNet.loadFromUri(modelUrl()),
    ])
    return mod
  })()
  faceModule = loading
  try {
    return await loading
  } catch (error) {
    if (faceModule === loading) faceModule = null
    throw error
  }
}

export async function fileToCanvas(file: File, maxEdge = 2048): Promise<HTMLCanvasElement> {
  let bitmap: ImageBitmap | null = null
  try {
    bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' })
  } catch {
    bitmap = await new Promise<ImageBitmap>((resolve, reject) => {
      const img = new Image()
      const url = URL.createObjectURL(file)
      img.onload = () => {
        URL.revokeObjectURL(url)
        resolve(img as unknown as ImageBitmap)
      }
      img.onerror = () => {
        URL.revokeObjectURL(url)
        reject(new Error('图片读取失败'))
      }
      img.src = url
    })
  }
  const scale = Math.min(1, maxEdge / Math.max(bitmap.width, bitmap.height))
  const canvas = document.createElement('canvas')
  canvas.width = Math.max(1, Math.round(bitmap.width * scale))
  canvas.height = Math.max(1, Math.round(bitmap.height * scale))
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('当前浏览器不支持图片处理')
  ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
  if (typeof bitmap.close === 'function') bitmap.close()
  return canvas
}

function cropFace(canvas: HTMLCanvasElement, box: { x: number; y: number; width: number; height: number }) {
  const pad = Math.round(Math.max(box.width, box.height) * 0.18)
  const x = Math.max(0, Math.floor(box.x - pad))
  const y = Math.max(0, Math.floor(box.y - pad))
  const w = Math.min(canvas.width - x, Math.ceil(box.width + pad * 2))
  const h = Math.min(canvas.height - y, Math.ceil(box.height + pad * 2))
  const out = document.createElement('canvas')
  out.width = Math.max(1, w)
  out.height = Math.max(1, h)
  const ctx = out.getContext('2d')
  if (!ctx) return ''
  ctx.drawImage(canvas, x, y, w, h, 0, 0, w, h)
  return out.toDataURL('image/jpeg', 0.72)
}

export async function detectFaces(canvas: HTMLCanvasElement): Promise<DetectedFace[]> {
  const mod = await loadFaceApi()
  const options = new mod.SsdMobilenetv1Options({ minConfidence: 0.65, maxResults: 40 })
  const results = await mod.detectAllFaces(canvas, options)
    .withFaceLandmarks()
    .withFaceDescriptors()
  return results.map((r, index) => {
    const b = r.detection.box
    const descriptor = Array.from(r.descriptor as Float32Array)
    return {
      index,
      descriptor,
      box: { x: b.x, y: b.y, width: b.width, height: b.height },
      crop: cropFace(canvas, b),
      detectionScore: r.detection.score,
    }
  })
}

export function euclideanDistance(a: number[], b: number[]) {
  if (a.length !== b.length) return Number.POSITIVE_INFINITY
  let sum = 0
  for (let i = 0; i < a.length; i++) {
    const d = a[i] - b[i]
    sum += d * d
  }
  return Math.sqrt(sum)
}

export function shouldAutoAssignFace(level: FaceMatch['level'], requireManualReview: boolean): boolean {
  return level === 'high' || (!requireManualReview && level === 'review')
}

export function matchFace(descriptor: number[], templates: FaceTemplate[], thresholds?: { high?: number; review?: number }): FaceMatch {
  const byWorker = new Map<number, { name: string; distance: number }>()
  for (const t of templates) {
    if (t.modelKey !== FACE_MODEL_KEY || t.descriptor.length !== descriptor.length) continue
    const d = euclideanDistance(descriptor, t.descriptor)
    const prev = byWorker.get(t.workerId)
    if (!prev || d < prev.distance) byWorker.set(t.workerId, { name: t.workerName, distance: d })
  }
  const ranked = [...byWorker.entries()].sort((a, b) => a[1].distance - b[1].distance)
  if (ranked.length === 0) return { workerId: null, workerName: '', distance: null, secondDistance: null, level: 'unknown' }
  const [workerId, best] = ranked[0]
  const secondDistance = ranked[1]?.[1].distance ?? null
  const margin = secondDistance == null ? 1 : secondDistance - best.distance
  let level: FaceMatch['level'] = 'unknown'
  const high = thresholds?.high ?? 0.45
  const review = thresholds?.review ?? 0.6
  if (best.distance < high && margin >= 0.05) level = 'high'
  else if (best.distance < review && margin >= 0.03) level = 'review'
  return { workerId, workerName: best.name, distance: best.distance, secondDistance, level }
}

function openDB(namespace = 'legacy'): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(`${DB_NAME}-${namespace}`, DB_VERSION)
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(STORE)) {
        const store = db.createObjectStore(STORE, { keyPath: 'id', autoIncrement: true })
        store.createIndex('workerId', 'workerId', { unique: false })
      }
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error || new Error('无法打开本地人脸模板库'))
  })
}

export async function listFaceTemplates(namespace = 'legacy'): Promise<FaceTemplate[]> {
  const db = await openDB(namespace)
  return new Promise((resolve, reject) => {
    const tx = db.transaction(STORE, 'readonly')
    const req = tx.objectStore(STORE).getAll()
    req.onsuccess = () => resolve(req.result as FaceTemplate[])
    req.onerror = () => reject(req.error)
    tx.oncomplete = () => db.close()
  })
}

export async function saveFaceTemplate(template: Omit<FaceTemplate, 'id' | 'createdAt'>, namespace = 'legacy') {
  const db = await openDB(namespace)
  return new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE, 'readwrite')
    tx.objectStore(STORE).add({ ...template, descriptor: Array.from(template.descriptor), createdAt: Date.now() })
    tx.oncomplete = () => { db.close(); resolve() }
    tx.onerror = () => { db.close(); reject(tx.error) }
  })
}

export async function deleteFaceTemplatesForWorker(workerId: number, namespace = 'legacy') {
  const db = await openDB(namespace)
  return new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE, 'readwrite')
    const index = tx.objectStore(STORE).index('workerId')
    const req = index.openKeyCursor(IDBKeyRange.only(workerId))
    req.onsuccess = () => {
      const cursor = req.result
      if (cursor) {
        tx.objectStore(STORE).delete(cursor.primaryKey)
        cursor.continue()
      }
    }
    tx.oncomplete = () => { db.close(); resolve() }
    tx.onerror = () => { db.close(); reject(tx.error) }
  })
}

export async function clearFaceTemplates(namespace = 'legacy') {
  const db = await openDB(namespace)
  return new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE, 'readwrite')
    tx.objectStore(STORE).clear()
    tx.oncomplete = () => { db.close(); resolve() }
    tx.onerror = () => { db.close(); reject(tx.error) }
  })
}