// 底部避让（--app-bottom-inset）
//
// 背景（Gitee issue IKNAOC）：早期反馈过「飞牛手机 App 里安卓三键导航条压在
// 底部菜单上」。当时的做法是按安卓 UA 兜底留 48px，但 2026-11-28 用户实测
// 安卓 Chrome 与飞牛 App 里底栏本来就贴底，那 48px 反而成了刺眼的空白。
//
// 做法（2026-11-28 改口径：默认不留白）：
// - 自动档：**一律不留白**，只认 env(safe-area-inset-bottom) 的实测值。
//   早期写的是「安卓 WebView 兜底 48px」，但用户实测（安卓 Chrome 与飞牛 App）
//   底栏本来就贴底、系统栏并没有压住它，那 48px 变成底栏下面一条刺眼的空白。
//   与其按 UA 猜机型，不如默认贴底、真被压住时让用户在偏好设置里手动加；
// - 手动档：偏好设置里可切 0 / 24 / 48 / 72px（个别 ROM 确实会压住底栏，
//   用户可自己调，设置只影响这台设备）；
// - 结果写进 <html> 的 CSS 变量 --app-bottom-inset，底部导航、main 的
//   底部内边距、贴底弹窗（Modal / ConfirmDialog）全部读同一个变量。
// 设置存 localStorage——这是「本机这台设备」的观感参数，不进服务端配置。

const STORAGE_KEY = 'workl…set'

/** 'auto' 或手动档位对应的 px 数 */
export type InsetMode = 'auto' | number

export const INSET_PRESETS: { value: InsetMode; label: string }[] = [
  { value: 'auto', label: '自动' },
  { value: 0, label: '不预留' },
  { value: 24, label: '较窄' },
  { value: 48, label: '标准' },
  { value: 72, label: '较宽' },
]

export function readInsetMode(): InsetMode {
  const raw = localStorage.getItem(STORAGE_KEY)
  if (raw === null || raw === 'auto') return 'auto'
  const n = Number(raw)
  return Number.isFinite(n) && n >= 0 && n <= 160 ? n : 'auto'
}

/** 实测 env(safe-area-inset-bottom)：探针元素量计算值，iOS/安卓 WebView 都准 */
function measureEnvInset(): number {
  const probe = document.createElement('div')
  probe.style.cssText =
    'position:fixed;bottom:0;left:0;width:0;height:0;padding-bottom:env(safe-area-inset-bottom);visibility:hidden;pointer-events:none'
  document.body.appendChild(probe)
  const v = parseFloat(getComputedStyle(probe).paddingBottom) || 0
  probe.remove()
  return v
}

/** 当前模式换算出的实际 px */
export function resolveInsetPx(mode: InsetMode): number {
  const env = measureEnvInset()
  // 自动档只认 env()：系统栏真压住底栏时（iOS 刘海机、个别安卓 ROM）浏览器会
  // 把高度报进 env(safe-area-inset-bottom)，不需要也不该按 UA 猜着加。
  if (mode !== 'auto') return Math.max(mode, env)
  return env
}

/** 把当前档位写进 --app-bottom-inset；主题/旋转/档位变化后都应调用 */
export function applyBottomInset(mode: InsetMode = readInsetMode()): number {
  const px = resolveInsetPx(mode)
  document.documentElement.style.setProperty('--app-bottom-inset', `${px}px`)
  return px
}

export function setBottomInset(mode: InsetMode): void {
  if (mode === 'auto') localStorage.removeItem(STORAGE_KEY)
  else localStorage.setItem(STORAGE_KEY, String(mode))
  applyBottomInset(mode)
}

let wired = false
/** 应用启动时调用一次：立即生效 + 视口变化（旋转、折叠屏展开）后重新量测 */
export function watchBottomInset(): void {
  if (wired) return
  wired = true
  applyBottomInset()
  const reapply = () => applyBottomInset()
  window.addEventListener('resize', reapply)
  window.addEventListener('orientationchange', reapply)
}
