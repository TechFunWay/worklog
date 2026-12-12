<template>
  <Teleport to="body">
    <Transition name="modal">
      <div v-if="support.show" class="fixed inset-0 z-50 flex items-center justify-center p-4" @click.self="support.dismiss()">
        <div class="absolute inset-0 bg-black/55" @click="support.dismiss()"></div>
        <!-- 主弹窗：单步流程（2026-12-12 统一口径，对齐 rental / bill）：
             点「已支持」即发送一次匿名计数并永久抑制，不再询问金额。 -->
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby="support-modal-title"
          class="dialog-panel relative w-full max-w-[320px] rounded-2xl px-5 pt-5 pb-4 text-center"
        >
          <button
            class="absolute right-2 top-2 z-10 inline-flex items-center justify-center min-w-11 min-h-11 rounded-xl text-muted-foreground hover:text-foreground hover:bg-muted transition-colors"
            aria-label="关闭"
            @click="support.dismiss()"
          >
            <svg class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12" /></svg>
          </button>

          <div class="mx-auto mb-2 flex h-11 w-11 items-center justify-center rounded-xl bg-brand-gradient shadow-glow">
            <span class="text-xl">☕</span>
          </div>
          <h3 id="support-modal-title" class="mb-1 text-[15px] font-bold text-foreground">你觉得它值多少？</h3>

          <p class="mb-2 whitespace-nowrap text-[10px] leading-4 text-muted-foreground">
            按你认可的价值支持，<strong class="text-foreground">不支持也不影响使用，全凭自愿</strong>。
          </p>

          <div class="my-1.5 flex justify-center">
            <div>
              <img
                :src="donateQr"
                alt="微信赞赏码"
                width="352"
                height="480"
                decoding="async"
                class="mx-auto h-auto w-[200px] max-w-full cursor-zoom-in rounded-lg border border-border bg-white object-contain p-1.5"
                @error="hideQrOnError"
                @click="qrZoom = true"
              />
              <span class="mt-0.5 block text-[10px] text-muted-foreground">微信扫码赞赏 · 点按放大</span>
            </div>
          </div>

          <p class="mt-1.5 whitespace-nowrap text-[9px] leading-3 text-muted-foreground/80">
            已支付可点「已支持」发送一次匿名计数（与支付记录无关）
          </p>

          <p v-if="support.errorText" class="mt-1.5 text-xs text-rose-500">{{ support.errorText }}</p>

          <div class="mt-3 flex justify-center gap-2.5 border-t border-border pt-3">
            <button class="btn-ghost flex-1 px-3 py-1.5 text-[13px]" :disabled="support.sending" @click="support.dismiss()">暂不支持</button>
            <button class="btn-brand flex-1 px-3 py-1.5 text-[13px]" :disabled="support.sending" @click="onConfirm">
              {{ support.sending ? '发送中…' : '❤ 已支持' }}
            </button>
          </div>
        </div>
      </div>
    </Transition>

    <!-- 收款码放大层：手机可长按保存，桌面点遮罩关闭 -->
    <div v-if="qrZoom" class="fixed inset-0 z-[60] flex items-center justify-center bg-black/70 p-4" @click="qrZoom = false">
      <div class="relative w-full max-w-[420px] text-center">
        <button
          type="button"
          class="absolute -right-2 -top-3 z-10 inline-flex h-9 w-9 items-center justify-center rounded-full bg-surface text-foreground shadow-card ring-1 ring-border"
          aria-label="关闭放大收款码"
          @click="qrZoom = false"
        >
          <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12" /></svg>
        </button>
        <img :src="donateQr" alt="微信赞赏码（放大）" class="mx-auto max-h-[90dvh] w-full max-w-[420px] rounded-xl border border-border bg-white object-contain p-2" @click.stop />
        <p class="mt-3 text-xs text-white/85">长按图片可保存或转发，再用微信扫一扫</p>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useSupportStore } from '../stores/support'
import donateQr from '../assets/donate-wechat.png'

const support = useSupportStore()
const qrZoom = ref(false)

// 主弹窗关闭时一并收起放大层，避免下次打开时残留
watch(() => support.show, visible => {
  if (!visible) qrZoom.value = false
})

// 「已支持」：先永久记住（点按即视为已支持），再发送匿名计数；
// 发送失败留在弹窗里给出错误文案，不影响本地已支持状态。
async function onConfirm() {
  await support.confirmSupported()
}

function hideQrOnError(e: Event) {
  ;(e.currentTarget as HTMLImageElement).style.display = 'none'
}
</script>

<style scoped>
.modal-enter-active,
.modal-leave-active {
  transition: opacity 0.25s ease;
}
.modal-enter-from,
.modal-leave-to {
  opacity: 0;
}
.modal-enter-from > div.relative,
.modal-leave-to > div.relative {
  transform: scale(0.96);
}
</style>
