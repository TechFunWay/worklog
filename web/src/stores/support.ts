import { defineStore } from 'pinia'
import { ref } from 'vue'
import { getVersion } from '../api/config'
import { donateSupport } from '../api/system'

// 只有“已支持”永久抑制自动提示；暂不支持/关闭只抑制当前版本。
// 所有键都带 worklog 前缀，避免飞牛网关同源下与兄弟应用串扰。
const KEY_SUPPORTED_VERSION = 'worklog.donate_supported_version'
const LEGACY_KEY_SUPPORTED = 'worklog.donate_supported'
const KEY_AUTO_PROMPT_VERSION = 'worklog.donate_auto_prompt_version'
const KEY_BANNER_DISMISSED_VERSION = 'worklog.donate_banner_dismissed_version'

function lsGet(key: string): string | null {
  try { return localStorage.getItem(key) } catch { return null }
}

function lsSet(key: string, value: string) {
  try { localStorage.setItem(key, value) } catch { /* 隐私模式下不可用，忽略 */ }
}

function lsRemove(key: string) {
  try { localStorage.removeItem(key) } catch { /* 隐私模式下不可用，忽略 */ }
}

function markSupported(version: string) {
  // 版本接口失败时也用永久键挡住自动提示；拿到版本后 init 会补写真实版本。
  lsSet(KEY_SUPPORTED_VERSION, version || 'unknown')
  lsRemove(LEGACY_KEY_SUPPORTED)
}

function hasSupported(): boolean {
  return !!lsGet(KEY_SUPPORTED_VERSION)
}

/** 只迁移可证明属于 worklog 的旧键；裸键不信任、不删除。 */
function migrateLegacySupported(version: string): string {
  const current = lsGet(KEY_SUPPORTED_VERSION) || ''
  if (current) {
    lsRemove(LEGACY_KEY_SUPPORTED)
    if (current === 'unknown' && version) {
      lsSet(KEY_SUPPORTED_VERSION, version)
      return version
    }
    return current
  }
  if (lsGet(LEGACY_KEY_SUPPORTED) === '1' && version) {
    lsSet(KEY_SUPPORTED_VERSION, version)
    lsRemove(LEGACY_KEY_SUPPORTED)
    return version
  }
  return ''
}

function shouldAutoPrompt(version: string): boolean {
  return !!version && !hasSupported() && lsGet(KEY_AUTO_PROMPT_VERSION) !== version
}

function markVersionPrompted(version: string) {
  if (version) lsSet(KEY_AUTO_PROMPT_VERSION, version)
}

function isSupportedFor(appVersion: string, storedVersion: string | null): boolean {
  if (!storedVersion || !appVersion) return false
  return storedVersion === appVersion
}

export const useSupportStore = defineStore('support', () => {
  const show = ref(false)
  const sending = ref(false)
  const errorText = ref('')
  const appVersion = ref('')
  const supportedVersion = ref(lsGet(KEY_SUPPORTED_VERSION) || '')
  const donateSupported = ref(false)
  const bannerVisible = ref(false)

  async function init(isAdmin: boolean, info?: { version?: string }) {
    if (!isAdmin) return
    if (info) {
      appVersion.value = info.version || ''
    } else {
      try {
        const res = await getVersion()
        if (res.data?.code === 0 && res.data.data) {
          appVersion.value = res.data.data.version || ''
        }
      } catch { /* 版本接口失败不影响使用 */ }
    }

    supportedVersion.value = migrateLegacySupported(appVersion.value) || supportedVersion.value
    refreshSupported()
    maybeShowBanner()
    if (shouldAutoPrompt(appVersion.value)) setTimeout(scheduleModal, 1500)
  }

  function refreshSupported() {
    donateSupported.value = isSupportedFor(appVersion.value, supportedVersion.value || null)
  }

  function maybeShowBanner() {
    const dismissedVersion = lsGet(KEY_BANNER_DISMISSED_VERSION)
    bannerVisible.value = !donateSupported.value &&
      (!appVersion.value || dismissedVersion !== appVersion.value)
  }

  function scheduleModal(attempt = 0) {
    if (!shouldAutoPrompt(appVersion.value)) return
    // 已有其它弹窗（安全问题、记工、导入等）时不要叠上去，等用户关掉再弹；
    // 重试期间不写版本标记，避免「等了 20 次却再也不弹」。
    if (document.querySelector('[role="dialog"], .dialog-panel')) {
      if (attempt < 20) setTimeout(() => scheduleModal(attempt + 1), 1500)
      return
    }
    markVersionPrompted(appVersion.value)
    show.value = true
  }

  /** 手动打开只抑制当前版本，不视为已支持；横幅一并收起（对齐 bill/rental）。 */
  function open() {
    markVersionPrompted(appVersion.value)
    if (appVersion.value) lsSet(KEY_BANNER_DISMISSED_VERSION, appVersion.value)
    bannerVisible.value = false
    errorText.value = ''
    show.value = true
  }

  /** 关闭横幅只抑制当前版本；升级后重新展示。 */
  function dismissBanner() {
    markVersionPrompted(appVersion.value)
    if (appVersion.value) lsSet(KEY_BANNER_DISMISSED_VERSION, appVersion.value)
    bannerVisible.value = false
  }

  /** 暂不支持/关闭弹窗只抑制当前版本。 */
  function dismiss() {
    markVersionPrompted(appVersion.value)
    show.value = false
    errorText.value = ''
  }

  /** 「已支持」：先永久记住（点按即视为已支持），再发送一次匿名计数；
   *  发送失败留在弹窗里给错误文案，本地已支持状态不变。 */
  async function confirmSupported(): Promise<boolean> {
    markSupported(appVersion.value)
    supportedVersion.value = lsGet(KEY_SUPPORTED_VERSION) || appVersion.value
    refreshSupported()
    bannerVisible.value = false
    sending.value = true
    errorText.value = ''
    let ok = false
    try {
      const res = await donateSupport()
      ok = res.status === 200 && res.data?.code === 0 && res.data.data?.ok === true
    } catch {
      ok = false
    }
    sending.value = false
    if (ok) {
      show.value = false
    } else {
      errorText.value = '发送失败，请稍后重试（不影响你的支持 ❤）'
    }
    return ok
  }

  return {
    show, sending, errorText, donateSupported, appVersion, supportedVersion, bannerVisible,
    init, open, dismiss, dismissBanner, confirmSupported,
  }
})
