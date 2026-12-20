import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import { createServer } from 'vite'
import { createPinia, setActivePinia } from 'pinia'
import { parse as parseSfc } from 'vue/compiler-sfc'
import * as ts from 'typescript'

const webRoot = fileURLToPath(new URL('../', import.meta.url))
let server
let supportModule
let assetUrlModule
let latestRequestModule
let percentModule
let faceRecognitionModule
let hour2dayModule

function createStorage() {
  const values = new Map()
  return {
    getItem(key) { return values.has(String(key)) ? values.get(String(key)) : null },
    setItem(key, value) { values.set(String(key), String(value)) },
    removeItem(key) { values.delete(String(key)) },
    clear() { values.clear() },
    key(index) { return Array.from(values.keys())[index] ?? null },
    get length() { return values.size },
  }
}

before(async () => {
  server = await createServer({
    root: webRoot,
    server: { middlewareMode: true },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
    plugins: [{
      name: 'mock-support-api',
      enforce: 'pre',
      resolveId(source, importer) {
        if (!importer?.endsWith('/src/stores/support.ts')) return
        if (source === '../api/config') return '\0mock-config'
        if (source === '../api/system') return '\0mock-system'
      },
      load(id) {
        if (id === '\0mock-config') {
          return 'export async function getVersion(){ return { data: { code: 0, data: { version: "v1" } } } }'
        }
        if (id === '\0mock-system') {
          return 'export async function donateSupport(){ return { status: 200, data: { code: 0, data: { ok: true } } } }'
        }
      },
    }],
  })
  ;[supportModule, assetUrlModule, latestRequestModule, percentModule, faceRecognitionModule, hour2dayModule] = await Promise.all([
    server.ssrLoadModule('/src/stores/support.ts'),
    server.ssrLoadModule('/src/utils/asset-url.ts'),
    server.ssrLoadModule('/src/utils/latest-request.ts'),
    server.ssrLoadModule('/src/utils/percent.ts'),
    server.ssrLoadModule('/src/utils/face-recognition.ts'),
    server.ssrLoadModule('/src/utils/hour2day.ts'),
  ])
})

after(async () => {
  await server?.close()
})

beforeEach(() => {
  globalThis.localStorage = createStorage()
  setActivePinia(createPinia())
})

function makeSupportStore() {
  return supportModule.useSupportStore()
}

async function readComponent(relativePath) {
  const source = await readFile(new URL(relativePath, import.meta.url), 'utf8')
  const { descriptor, errors } = parseSfc(source)
  assert.deepEqual(errors, [])
  return descriptor
}

function findNode(node, predicate) {
  if (!node) return null
  if (predicate(node)) return node
  for (const child of node.children ?? []) {
    const found = findNode(child, predicate)
    if (found) return found
  }
  return null
}

function componentSourceFile(descriptor) {
  assert.ok(descriptor.scriptSetup, '组件缺少 script setup')
  return ts.createSourceFile(
    'component.ts',
    descriptor.scriptSetup.content,
    ts.ScriptTarget.Latest,
    true,
    ts.ScriptKind.TS,
  )
}

function findFunction(descriptor, name) {
  const sourceFile = componentSourceFile(descriptor)
  const statement = sourceFile.statements.find(
    node => ts.isFunctionDeclaration(node) && node.name?.text === name,
  )
  assert.ok(statement, `组件缺少函数 ${name}`)
  return { sourceFile, statement }
}

function findVariable(descriptor, name) {
  const sourceFile = componentSourceFile(descriptor)
  for (const statement of sourceFile.statements) {
    if (!ts.isVariableStatement(statement)) continue
    for (const declaration of statement.declarationList.declarations) {
      if (ts.isIdentifier(declaration.name) && declaration.name.text === name) return declaration
    }
  }
  assert.fail(`组件缺少变量 ${name}`)
}

// 从 Vue 文件里提取一个不依赖组件上下文的纯函数，直接执行生产源码里的实现。
function loadPureFunction(descriptor, name) {
  const { sourceFile, statement } = findFunction(descriptor, name)
  const output = ts.transpileModule(statement.getText(sourceFile), {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext },
  }).outputText
  return runInNewContext(`${output}\n${name}`)
}

test('应用内资源按 BASE_URL 拼接，上传图标与 favicon 不再落根路径', async () => {
  const { resolveAppUrl, DEFAULT_FAVICON } = assetUrlModule
  assert.equal(DEFAULT_FAVICON, 'favicon.ico')
  assert.equal(resolveAppUrl('/uploads/app-icon.png', '/app/worklog/'), '/app/worklog/uploads/app-icon.png')
  assert.equal(resolveAppUrl('uploads/app-icon.png', '/app/worklog/'), '/app/worklog/uploads/app-icon.png')
  assert.equal(resolveAppUrl('/app/worklog/uploads/app-icon.png', '/app/worklog/'), '/app/worklog/uploads/app-icon.png')
  assert.equal(resolveAppUrl('/favicon.ico', '/'), '/favicon.ico')
  assert.equal(resolveAppUrl('/favicon.ico', './'), './favicon.ico')
  assert.equal(resolveAppUrl('https://example.com/icon.png', '/app/worklog/'), 'https://example.com/icon.png')

  const indexHtml = await readFile(new URL('../index.html', import.meta.url), 'utf8')
  const authSource = await readFile(new URL('../src/stores/auth.ts', import.meta.url), 'utf8')
  assert.doesNotMatch(indexHtml, /(?:href|src)=["']\/favicon/)
  assert.match(indexHtml, /%BASE_URL%favicon\.svg/)
  assert.doesNotMatch(authSource, /["']\/favicon\.ico["']/)
})

test('永久支持键使用 worklog 前缀，不信任也不删除裸键', async () => {
  localStorage.setItem('donate_supported_version', 'v1')
  localStorage.setItem('worklog.donate_auto_prompt_version', 'v1')
  const store = makeSupportStore()
  await store.init(true, { version: 'v1' })

  assert.equal(store.supportedVersion, '')
  assert.equal(store.donateSupported, false)
  assert.equal(localStorage.getItem('donate_supported_version'), 'v1')
  assert.equal(localStorage.getItem('worklog.donate_supported_version'), null)
})

test('读取并写入 worklog.donate_supported_version', async () => {
  localStorage.setItem('worklog.donate_supported_version', 'v1')
  localStorage.setItem('worklog.donate_auto_prompt_version', 'v1')
  const store = makeSupportStore()
  await store.init(true, { version: 'v1' })

  assert.equal(store.supportedVersion, 'v1')
  assert.equal(store.donateSupported, true)
  assert.equal(store.bannerVisible, false)
})

test('只迁移可证明属于 worklog 的旧支持键', async () => {
  localStorage.setItem('worklog.donate_supported', '1')
  localStorage.setItem('worklog.donate_auto_prompt_version', 'v1')
  const store = makeSupportStore()
  await store.init(true, { version: 'v1' })

  assert.equal(localStorage.getItem('worklog.donate_supported_version'), 'v1')
  assert.equal(localStorage.getItem('worklog.donate_supported'), null)
  assert.equal(store.supportedVersion, 'v1')
  assert.equal(store.donateSupported, true)
})

test('已支持单步写入永久前缀键且不碰裸键（2026-12-12 统一口径）', async () => {
  localStorage.setItem('donate_supported_version', 'other-app')
  localStorage.setItem('worklog.donate_auto_prompt_version', 'v1')
  const store = makeSupportStore()
  await store.init(true, { version: 'v1' })
  // 点「已支持」一步完成：先永久记住，再发匿名计数，成功后关弹窗。
  const ok = await store.confirmSupported()

  assert.equal(ok, true)
  assert.equal(localStorage.getItem('worklog.donate_supported_version'), 'v1')
  assert.equal(localStorage.getItem('donate_supported_version'), 'other-app')
  assert.equal(store.donateSupported, true)
  assert.equal(store.bannerVisible, false)
  assert.equal(store.show, false)
})

test('关闭横幅后同版本重 init 不再出现，升级后重置', async () => {
  localStorage.setItem('worklog.donate_auto_prompt_version', 'v1')
  const store = makeSupportStore()
  await store.init(true, { version: 'v1' })
  assert.equal(store.bannerVisible, true)

  store.dismissBanner()
  assert.equal(store.bannerVisible, false)
  assert.equal(localStorage.getItem('worklog.donate_banner_dismissed_version'), 'v1')

  await store.init(true, { version: 'v1' })
  assert.equal(store.bannerVisible, false)

  // 模拟应用重载后同版本再次初始化。
  setActivePinia(createPinia())
  const reloaded = makeSupportStore()
  await reloaded.init(true, { version: 'v1' })
  assert.equal(reloaded.bannerVisible, false)

  localStorage.setItem('worklog.donate_auto_prompt_version', 'v2')
  await reloaded.init(true, { version: 'v2' })
  assert.equal(reloaded.bannerVisible, true)
})

test('快速翻月只允许最新请求提交', () => {
  const guard = latestRequestModule.createLatestRequestGuard()
  const first = guard.begin()
  const second = guard.begin()
  const committed = []
  if (first.isLatest()) committed.push('first')
  if (second.isLatest()) committed.push('second')
  assert.deepEqual(committed, ['second'])

  guard.invalidate()
  assert.equal(second.isLatest(), false)
})

test('月份组件使用请求序号和 y/m/wid 快照阻止旧响应覆盖', async () => {
  const source = await readFile(new URL('../src/components/MonthMultiPicker.vue', import.meta.url), 'utf8')
  assert.match(source, /createLatestRequestGuard/)
  assert.match(source, /const snapshot = \{ y: view\.value\.y, m: view\.value\.m, wid:/)
  assert.match(source, /if \(!request\.isLatest\(\)\) return/)
})

test('六段图表百分比用最大余数法，合计恰好 100%', () => {
  const { allocatePercentages } = percentModule
  assert.deepEqual(allocatePercentages([1, 1, 1, 1, 1, 1]), [17, 17, 17, 17, 16, 16])
  assert.deepEqual(allocatePercentages([1, 1, 1]), [34, 33, 33])
  assert.deepEqual(allocatePercentages([0, 0]), [0, 0])

  for (const amounts of [[1, 2, 3, 4, 5, 6], [7, 11, 13, 17, 19, 23], [3, 3, 3, 3, 3, 3, 3]]) {
    const percentages = allocatePercentages(amounts)
    assert.equal(percentages.reduce((sum, value) => sum + value, 0), 100)
  }
})

test('下拉选项浮层阻止外部 pointerdown/click 提前关闭菜单', async () => {
  const descriptor = await readComponent('../src/components/SelectMenu.vue')
  const pop = findNode(
    descriptor.template.ast,
    node => node.props?.some(
      prop => prop.type === 6 && prop.name === 'ref' && prop.value?.content === 'pop',
    ),
  )
  assert.ok(pop, 'SelectMenu 缺少选项浮层')

  for (const eventName of ['pointerdown', 'click']) {
    const directive = pop.props.find(
      prop => prop.type === 7 && prop.name === 'on' && prop.arg?.content === eventName,
    )
    assert.ok(directive, `选项浮层缺少 @${eventName}`)
    assert.ok(
      directive.modifiers?.some(modifier => modifier.content === 'stop'),
      `选项浮层的 @${eventName} 必须保留浮层内事件，配合捕获层的 contains 判断`,
    )
  }

  const { sourceFile, statement } = findFunction(descriptor, 'onPointerDown')
  assert.match(statement.getText(sourceFile), /pop\.value\?\.contains\(t\)/)
})

test('弹窗原生日期/时间选择器跳过 60ms 平滑滚动', async () => {
  const descriptor = await readComponent('../src/components/Modal.vue')
  const pickerTypes = findVariable(descriptor, 'NATIVE_PICKER_TYPES')
  assert.ok(pickerTypes.initializer && ts.isNewExpression(pickerTypes.initializer))
  const values = pickerTypes.initializer.arguments?.[0]?.elements?.map(element => element.text)
  assert.deepEqual(values, ['date', 'time', 'datetime-local', 'month', 'week'])

  const { sourceFile, statement } = findFunction(descriptor, 'onFocusIn')
  assert.ok(ts.isBlock(statement.body))
  const nativeIf = statement.body.statements.find(
    node => ts.isIfStatement(node) && /NATIVE_PICKER_TYPES\.has/.test(node.expression.getText(sourceFile)),
  )
  assert.ok(nativeIf, '原生日期/时间选择器缺少专用分支')
  assert.match(nativeIf.thenStatement.getText(sourceFile), /behavior:\s*['"]auto['"]/)
  assert.match(nativeIf.thenStatement.getText(sourceFile), /\breturn\b/)
  assert.doesNotMatch(nativeIf.thenStatement.getText(sourceFile), /setTimeout/)

  const smoothIf = statement.body.statements.find(
    node => ts.isIfStatement(node) && /setTimeout/.test(node.getText(sourceFile)),
  )
  assert.ok(smoothIf, '普通输入框仍应保留键盘遮挡时的平滑滚动')
  assert.match(smoothIf.getText(sourceFile), /smooth/)
  assert.ok(nativeIf.pos < smoothIf.pos, '原生选择器分支必须先于普通输入框分支返回')
})

test('记工编辑工钱兜底不把补贴或扣款混进纯工钱', async () => {
  const descriptor = await readComponent('../src/views/RecordsView.vue')
  const recordWageCents = loadPureFunction(descriptor, 'recordWageCents')

  assert.equal(recordWageCents({ wage_cents: 0, amount_cents: 1500, subsidy_cents: 1500, deduct_cents: 0 }), 0)
  assert.equal(recordWageCents({ wage_cents: 0, amount_cents: 1000, subsidy_cents: 0, deduct_cents: 500 }), 0)
  assert.equal(recordWageCents({ wage_cents: 0, amount_cents: 30000, subsidy_cents: 0, deduct_cents: 0 }), 30000)
  assert.equal(recordWageCents({ wage_cents: 30000, amount_cents: 31500, subsidy_cents: 1500, deduct_cents: 0 }), 30000)
  assert.equal(recordWageCents({ amount_cents: 30000, subsidy_cents: 0, deduct_cents: 0 }), 0)
})
test('安全问题提示聚焦安全问题，不抢焦点到修改密码', async () => {
  const layout = await readComponent('../src/layouts/MainLayout.vue')
  const profile = await readComponent('../src/views/ProfileView.vue')

  assert.doesNotMatch(profile.template.content, /\bautofocus\b/)
  assert.match(profile.template.content, /ref="securitySection"/)

  const goToSecurityQuestions = findFunction(layout, 'goToSecurityQuestions')
  assert.match(
    goToSecurityQuestions.statement.getText(goToSecurityQuestions.sourceFile),
    /query:\s*\{\s*focus:\s*['"]security-questions['"]\s*\}/,
  )

  const focusSecurityQuestions = findFunction(profile, 'focusSecurityQuestions')
  const focusSource = focusSecurityQuestions.statement.getText(focusSecurityQuestions.sourceFile)
  assert.match(focusSource, /securitySection\.value/)
  assert.match(focusSource, /\.focus\(/)
})
test('人脸描述子距离与候选阈值保持可解释', () => {
  const { euclideanDistance, matchFace, FACE_MODEL_KEY } = faceRecognitionModule
  assert.equal(euclideanDistance([0, 0], [3, 4]), 5)
  const template = (workerId, workerName, descriptor) => ({ workerId, workerName, descriptor, modelKey: FACE_MODEL_KEY, createdAt: 1 })
  const high = matchFace([0, 0], [template(1, '甲', [0.1, 0]), template(2, '乙', [1, 1])])
  assert.equal(high.workerId, 1)
  assert.equal(high.level, 'high')
  const review = matchFace([0, 0], [template(1, '甲', [0.5, 0]), template(2, '乙', [0.56, 0])])
  assert.equal(review.level, 'review')
  const unknown = matchFace([0, 0], [template(1, '甲', [0.8, 0]), template(2, '乙', [0.82, 0])])
  assert.equal(unknown.level, 'unknown')
})


test('未知人脸永不自动指派，关闭复核也只接受待复核', () => {
  const { shouldAutoAssignFace } = faceRecognitionModule
  assert.equal(shouldAutoAssignFace('high', true), true)
  assert.equal(shouldAutoAssignFace('review', true), false)
  assert.equal(shouldAutoAssignFace('review', false), true)
  assert.equal(shouldAutoAssignFace('unknown', false), false)
})

test('不分工地拍照场次使用 none 过滤，不回落全部工地', async () => {
  const source = await readFile(new URL('../src/views/PhotoAttendanceView.vue', import.meta.url), 'utf8')
  assert.match(source, /project_id: projectId\.value === '' \? 'none' : projectId\.value/)
})

test('考勤页面与图片使用真实工天，不把纯拍照计为点工', async () => {
  const [view, snapshot, api] = await Promise.all([
    readFile(new URL('../src/views/AttendanceView.vue', import.meta.url), 'utf8'),
    readFile(new URL('../src/components/AttendanceSnapshot.vue', import.meta.url), 'utf8'),
    readFile(new URL('../src/api/worklog.ts', import.meta.url), 'utf8'),
  ])
  assert.match(view, /monthData\?\.work_days/)
  assert.match(view, /rangeTotal\?\.work_days/)
  assert.match(snapshot, /totals\.work_days/)
  assert.match(snapshot, /total\.work_days/)
  assert.match(api, /work_days: number/)
})

test('统计页出勤天使用去重 attend_days', async () => {
  const source = await readFile(new URL('../src/views/StatsView.vue', import.meta.url), 'utf8')
  assert.match(source, /r\.attend_days/)
  assert.match(source, /totalRow\.attend_days/)
})

test('拍照日期工地场次变化轮换幂等键', async () => {
  const source = await readFile(new URL('../src/views/PhotoAttendanceView.vue', import.meta.url), 'utf8')
  assert.match(source, /watch\(\[date, projectId, slot\]/)
  assert.match(source, /sessionKey\.value = newKey\(\)/)
})
test('拍照考勤页面明确照片不上传且保留人工勾选', async () => {
  const source = await readFile(new URL('../src/views/PhotoAttendanceView.vue', import.meta.url), 'utf8')
  assert.match(source, /照片不会上传/)
  assert.match(source, /手动勾选工人/)
  assert.match(source, /confirmPhotoAttendance/)
  assert.doesNotMatch(source, /FormData/)
})
test('工时统计三种不足取整与正常加班分别折算', () => {
  const { roundHoursToDays, computeSplitDays } = hour2dayModule
  assert.equal(roundHoursToDays(7, 8, 'ceil'), 1)
  assert.equal(roundHoursToDays(7, 8, 'floor'), 0)
  assert.equal(roundHoursToDays(7, 8, 'round'), 1)
  assert.equal(roundHoursToDays(3, 8, 'round'), 0)
  assert.deepEqual(computeSplitDays(8, 4, 8, 4, 'ceil'), { normalDays: 1, overtimeDays: 1, totalDays: 2 })
  assert.deepEqual(computeSplitDays(10, 0, 8, 4, 'ceil'), { normalDays: 2, overtimeDays: 0, totalDays: 2 })
})

test('工时统计保存只传正常/加班工时，不传 quantity', async () => {
  const source = await readFile(new URL('../src/views/RecordsView.vue', import.meta.url), 'utf8')
  assert.match(source, /payload\.normal_hours/)
  assert.match(source, /payload\.overtime_hours/)
  assert.match(source, /hour2day_split/)
})
test('规则中心使用 typed 表单、审计与软停用，不开放原始脚本', async () => {
  const view = await readFile(new URL('../src/views/BusinessRulesView.vue', import.meta.url), 'utf8')
  const api = await readFile(new URL('../src/api/rules.ts', import.meta.url), 'utf8')
  assert.match(view, /listRules/)
  assert.match(view, /createRule/)
  assert.match(view, /getRuleAudits/)
  assert.match(view, /hour2day|shift_conversion/)
  assert.match(view, /photo_attendance/)
  assert.doesNotMatch(view, /\balert\(|\bconfirm\(|\bprompt\(/)
  assert.match(api, /\/api\/worklog\/rules\/resolve/)
  assert.match(view, /expected_version: editing\.value\?\.version/)
})

test('记工日期条按日显示已记人数并标注底色', async () => {
  const [view, api] = await Promise.all([
    readFile(new URL('../src/views/RecordsView.vue', import.meta.url), 'utf8'),
    readFile(new URL('../src/api/worklog.ts', import.meta.url), 'utf8'),
  ])
  assert.match(api, /getRecordDayCounts/)
  assert.match(api, /\/api\/worklog\/records\/day-counts/)
  assert.match(view, /getRecordDayCounts/)
  assert.match(view, /worker_count/)
  assert.match(view, /\{\{ dayWorkerCount\(d\) \}\}人/)
  assert.match(view, /v-if="dayWorkerCount\(d\) > 0"[\s\S]{0,900}data-count-badge[\s\S]{0,600}absolute -top-2\.5/)
  assert.match(view, /w-\[40px\] sm:w-11 py-1\.5/)
  assert.match(view, /date-chip-recorded/)
  assert.match(view, /class="date-chip shrink-0"/)
  assert.match(view, /bg-brand-500\/10/)
  assert.match(view, /watch\(\[dateOptions, projectFilter\], loadDayCounts\)/)
  assert.ok((view.match(/await loadDayCounts\(\)/g) || []).length >= 3, '记工保存/一键记工/删除后都应刷新人数')
})
