import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'

// 安全响应头 script-src 只允许本站外链脚本：入口页不能再放内联脚本，
// 网关标记走 meta，主题初始化走 public/theme-init.js（由服务端显式放行）。
test('安全头 CSP 下入口页不依赖内联脚本，网关标记走 meta', async () => {
  const html = await readFile(new URL('../index.html', import.meta.url), 'utf8')
  assert.doesNotMatch(html, /<script(?![^>]*\bsrc\s*=)[^>]*>/i, '入口页不能有内联脚本')
  assert.match(html, /<meta name="fnos-gateway" content="__FNOS_GATEWAY_FLAG__" \/>/)
  assert.match(html, /<script src="%BASE_URL%theme-init\.js"><\/script>/)
  const init = await readFile(new URL('../public/theme-init.js', import.meta.url), 'utf8')
  assert.match(init, /worklog-theme-mode/)
  assert.match(init, /worklog-theme-brand/)
})

test('网关标记从页面 meta 读取，服务端显式放行 theme-init.js', async () => {
  const gateway = await readFile(new URL('../src/utils/gateway.ts', import.meta.url), 'utf8')
  assert.match(gateway, /querySelector\('meta\[name="fnos-gateway"\]'\)/)
  assert.doesNotMatch(gateway, /window\.__FNOS_GATEWAY__/)
  const server = await readFile(new URL('../../server/server/server.go', import.meta.url), 'utf8')
  assert.match(server, /__FNOS_GATEWAY_FLAG__/)
  assert.ok(server.includes('StaticFile("/theme-init.js"'))
})
