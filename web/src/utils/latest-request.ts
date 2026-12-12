// 快速翻月/切换工人时，只允许最后一次请求提交结果。
export function createLatestRequestGuard() {
  let sequence = 0

  return {
    begin() {
      const request = ++sequence
      return {
        request,
        isLatest: () => request === sequence,
      }
    },
    invalidate() {
      sequence += 1
    },
  }
}
