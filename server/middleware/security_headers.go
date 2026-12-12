package middleware

import (
	"github.com/gin-gonic/gin"
)

// SecurityHeaders 给所有响应补一组基础安全头。
//
// 背景：登录令牌存在 localStorage，一旦出现 XSS 影响会被放大；同时页面默认
// 可以被任意站点 iframe 嵌套，存在点击劫持风险。这里给的是不依赖具体页面
// 结构的兜底：
//   - nosniff：禁止浏览器猜 MIME（避免把上传的文本当脚本执行）；
//   - X-Frame-Options: DENY + CSP frame-ancestors 'none'：不允许被嵌套；
//   - Referrer-Policy: no-referrer：跨站跳转不泄漏应用内地址；
//   - Permissions-Policy：只保留拍照考勤需要的人脸相机与本地存储能力。
//
// CSP 只约束“不要执行外站脚本”，不限制内联样式，避免影响既有页面。
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(self), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		c.Next()
	}
}
