// 统一把应用内静态资源/上传文件映射到当前部署基路径。
// 飞牛网关会把应用挂在 /app/<appname>/ 下，根路径资源会 404；直连端口则保持 /。
export const DEFAULT_FAVICON = 'favicon.ico'

function isAbsoluteOrExternal(value: string): boolean {
  return /^(?:[a-z][a-z\d+.-]*:|\/\/)/i.test(value)
}

export function resolveAppUrl(path: string, baseUrl = '/'): string {
  const value = (path || '').trim()
  if (!value) return ''
  if (isAbsoluteOrExternal(value)) return value

  // Vite 也支持 base: './'，此时保留相对 URL，避免被当前深层路由拼坏。
  if (!baseUrl || baseUrl === '.' || baseUrl === './') {
    return `./${value.replace(/^\.?\//, '')}`
  }

  const base = baseUrl.startsWith('/') ? baseUrl : `/${baseUrl}`
  const baseWithSlash = base.endsWith('/') ? base : `${base}/`

  // 已经带基路径的配置不要重复拼接（例如 /app/worklog/uploads/icon.png）。
  if (base !== '/' && (value === base.slice(0, -1) || value.startsWith(baseWithSlash))) {
    return value.startsWith('/') ? value : `/${value}`
  }

  return `${baseWithSlash}${value.replace(/^\.?\//, '')}`
}
