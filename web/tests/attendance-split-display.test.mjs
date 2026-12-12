import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse as parseSfc } from 'vue/compiler-sfc'
import * as ts from 'typescript'

async function readComponent(relativePath) {
  const source = await readFile(new URL(relativePath, import.meta.url), 'utf8')
  const { descriptor, errors } = parseSfc(source)
  assert.deepEqual(errors, [])
  return descriptor
}

function loadPureFunction(descriptor, name) {
  const sourceFile = ts.createSourceFile('component.ts', descriptor.scriptSetup.content, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const statement = sourceFile.statements.find(
    node => ts.isFunctionDeclaration(node) && node.name?.text === name,
  )
  assert.ok(statement, `组件缺少函数 ${name}`)
  const output = ts.transpileModule(statement.getText(sourceFile), {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext },
  }).outputText
  return runInNewContext(`${output}\n${name}`)
}

test('考勤月历与图片使用显式拆项和纯拍照标志', async () => {
  const calendar = await readComponent('../src/views/AttendanceView.vue')
  const snapshot = await readComponent('../src/components/AttendanceSnapshot.vue')
  const calendarLabel = loadPureFunction(calendar, 'splitDaysLabel')
  const snapshotLabel = loadPureFunction(snapshot, 'splitDaysLabel')

  assert.equal(calendarLabel({ normalDays: 1, overtimeDays: 2, totalDays: 3 }), '正常 1 天 + 加班 2 天 = 合计 3 天')
  assert.equal(snapshotLabel({ normal_days: 1, overtime_days: 2, total_days: 3 }), '正常 1 天 + 加班 2 天 = 合计 3 天')

  assert.match(calendar.template.content, /cell\.totalDays > 0/)
  assert.match(calendar.template.content, /!cell\.photoOnly/)
  assert.match(calendar.template.content, /break-words/)
  assert.match(calendar.template.content, /min-w-0/)
  assert.doesNotMatch(calendar.template.content, /amount_cents\s*===\s*0/)
  assert.doesNotMatch(calendar.template.content, /cell\.photo\s*&&\s*cell\.count\s*===\s*0/)

  assert.match(snapshot.template.content, /cell\.total_days/)
  assert.match(snapshot.template.content, /!cell\.photo_only/)
  assert.match(snapshot.template.content, /cell\.photo_checkin/)
  assert.doesNotMatch(snapshot.template.content, /amount_cents\s*===\s*0/)
  assert.doesNotMatch(snapshot.template.content, /photo_checkin[^\n]*amount_cents/)
})

test('考勤 API 类型同步拆项与显式拍照字段', async () => {
  const source = await readFile(new URL('../src/api/worklog.ts', import.meta.url), 'utf8')
  for (const name of ['AttendanceCell', 'AttendanceGridCell']) {
    const match = source.match(new RegExp(`export interface ${name} \\{([\\s\\S]*?)\\n\\}`))
    assert.ok(match, `${name} 接口存在`)
    for (const field of ['normal_days', 'overtime_days', 'total_days', 'has_work', 'photo_only']) {
      assert.match(match[1], new RegExp(`\\b${field}\\b`), `${name} 包含 ${field}`)
    }
  }
})
