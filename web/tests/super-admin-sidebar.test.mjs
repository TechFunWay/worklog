import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'

const read = (relativePath) => readFile(new URL(relativePath, import.meta.url), 'utf8')

test('登录态把超级管理员也算管理员，并单独区分超级管理员', async () => {
  const source = await read('../src/stores/auth.ts')
  assert.match(source, /const isSuperAdmin = computed\(\(\) => user\.value\?\.role === 'super_admin'\)/)
  assert.match(source, /const isAdmin = computed\(\(\) => user\.value\?\.role === 'admin' \|\| isSuperAdmin\.value\)/)
  assert.match(source, /isAuthenticated, isAdmin, isSuperAdmin/)
  const profile = await read('../src/views/ProfileView.vue')
  assert.match(profile, /authStore\.isSuperAdmin \? '超级管理员'/)
})

test('用户管理页为超级管理员提供添加管理员入口与受保护账号的展示', async () => {
  const source = await read('../src/views/AdminUsersView.vue')
  assert.match(source, /v-if="authStore\.isSuperAdmin" @click="openCreateAdmin"/)
  assert.match(source, /<Modal v-model="createModalVisible" title="添加管理员">/)
  assert.match(source, /createUser\(\{ username: name, password: createPassword\.value, role: 'admin' \}\)/)
  assert.match(source, /user\.role === 'super_admin'/)
  assert.match(source, /超级管理员/)
  assert.match(source, /if \(user\.role === 'super_admin'\) return false/)
  assert.match(source, /if \(user\.role === 'admin' && !authStore\.isSuperAdmin\) return false/)
  assert.match(source, /async function submitCreateAdmin/)
  assert.match(source, /if \(createPassword\.value !== createPasswordConfirm\.value\)/)
  assert.match(source, /updateUser\(user\.id, \{ role: makeAdmin \? 'admin' : 'user' \}\)/)
  assert.match(source, /@click="createModalVisible = false"/)
  // 不能再用旧的“只有 admin 才显示管理员徽标”判断把超级管理员显示成普通用户
  assert.doesNotMatch(source, /<span v-if="user\.role === 'admin'"/)
})

test('手机侧栏抽屉止于底部导航上沿，底栏高度实测写入 CSS 变量', async () => {
  const source = await read('../src/layouts/MainLayout.vue')
  assert.match(source, /ref="bottomNavRef"/)
  assert.match(source, /--app-bottom-nav-height/)
  assert.match(source, /new ResizeObserver\(syncBottomNavHeight\)/)
  assert.match(source, /bottom: var\(--app-bottom-nav-height, 45px\)/)
  assert.match(source, /@click="sidebarOpen = false"/)
  // 侧栏外边距改由 aside 的 padding 承担，内层 h-full 不再因 margin 溢出视口底部
  assert.match(source, /app-sidebar fixed inset-y-0 left-0 z-40[^']*p-3 pr-0 lg:pr-3/)
  assert.match(source, /<div class="h-full rounded-2xl surface flex flex-col overflow-hidden">/)
  assert.doesNotMatch(source, /h-full m-3 mr-0 lg:mr-3/)
})
test('左侧菜单去掉底部登录信息与退出按钮，版本号移到首页，侧栏收窄', async () => {
  const layout = await read('../src/layouts/MainLayout.vue')
  assert.doesNotMatch(layout, /<!-- User card -->/)
  assert.doesNotMatch(layout, /<!-- Version -->/)
  assert.doesNotMatch(layout, /versionInfo|versionTitle/)
  assert.match(layout, /w-\[min\(17rem,78vw\)\] lg:w-60/)
  assert.match(layout, /lg:pl-60/)
  assert.doesNotMatch(layout, /lg:pl-72/)
  const home = await read('../src/views/HomeView.vue')
  assert.match(home, /import \{ getVersion \} from '\.\.\/api\/config'/)
  assert.match(home, /const versionInfo = ref\(''\)/)
  assert.match(home, /v-if="versionInfo"/)
  assert.match(home, /versionInfo\.value = `\$\{d\.version\}`/)
  // 首页左上角 Hero 内必须有版本号节点（绝对定位在右上角）
  assert.match(home, /flex flex-wrap items-center gap-1\.5 text-white\/80/)
  assert.doesNotMatch(home, /absolute right-3 top-3/)
  // 个人资料入口从左侧菜单移到右上角账号菜单（侧栏不再出现）
  assert.doesNotMatch(layout, /\{ to: '\/admin\/profile'/)
  assert.match(layout, /title="个人中心"/)
  assert.match(layout, /aria-label="个人中心"/)
  assert.match(layout, /<span class="text-\[10px\] text-muted-foreground">\{\{ roleText \}\}<\/span>/)
})