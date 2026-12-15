<template>
  <!-- block 而非 inline-block：inline-block 会形成行盒，基线以下多出约 16px 空隙，
       与同排输入框并排时控件顶部错开（工地 vs 单价）。这里用 block 让高度等于按钮本身。 -->
  <div ref="wrap" class="relative block w-full max-w-full text-left">
    <button
      ref="trigger"
      type="button"
      :disabled="disabled"
      class="input-field w-full min-w-0 !py-2 flex items-center justify-between gap-2 pr-3 text-left cursor-pointer disabled:cursor-not-allowed disabled:opacity-50"
      :aria-haspopup="'listbox'"
      :aria-expanded="open"
      @click="toggle"
      @keydown.escape.prevent="close"
      @keydown.down.prevent="open ? move(1) : openMenu()"
      @keydown.up.prevent="open ? move(-1) : openMenu()"
      @keydown.enter.prevent="open ? pickHighlighted() : openMenu()"
    >
      <span class="min-w-0 flex-1 truncate" :class="selected ? 'text-foreground' : 'text-muted-foreground'">
        {{ selectedLabel || placeholder || '请选择' }}
      </span>
      <svg
        class="w-4 h-4 shrink-0 text-muted-foreground transition-transform duration-200"
        :class="open ? 'rotate-180' : ''"
        fill="none" stroke="currentColor" viewBox="0 0 24 24"
      >
        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7" />
      </svg>
    </button>

    <Teleport to="body">
      <transition
        enter-active-class="transition duration-150 ease-out"
        enter-from-class="opacity-0 scale-95 -translate-y-1"
        leave-active-class="transition duration-100 ease-in"
        leave-to-class="opacity-0 scale-95"
      >
        <div
          v-if="open"
          ref="pop"
          role="listbox"
          class="fixed z-[90] rounded-xl border border-border bg-surface/95 dark:bg-[#191a28]/95 dark:border-gray-600 sm:backdrop-blur-xl shadow-2xl dark:shadow-[0_18px_44px_-10px_rgba(0,0,0,0.8),0_0_0_1px_rgba(255,255,255,0.06)] p-1.5 max-h-72 overflow-y-auto overscroll-contain"
          :style="popStyle"
          @pointerdown.stop
          @click.stop
        >
          <button
            v-for="(opt, i) in options"
            :key="opt.value"
            type="button"
            role="option"
            :aria-selected="opt.value === modelValue"
            class="w-full flex items-center justify-between gap-3 px-3 py-2 rounded-lg text-sm text-left transition-colors"
            :class="i === hi
              ? 'bg-brand-500/15 text-foreground'
              : 'text-muted-foreground hover:bg-brand-500/10 hover:text-foreground'"
            @click="pick(opt)"
            @pointerenter="hi = i"
          >
            <span class="truncate">{{ opt.label }}</span>
            <svg
              v-if="opt.value === modelValue"
              class="w-4 h-4 shrink-0 text-brand-400"
              fill="none" stroke="currentColor" viewBox="0 0 24 24"
            >
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M5 13l4 4L19 7" />
            </svg>
          </button>
        </div>
      </transition>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onBeforeUnmount } from 'vue'

export interface SelectOption {
  value: string | number
  label: string
}

const props = withDefaults(defineProps<{
  // 允许 undefined：表单里「未选择」的可选 id 字段（如计件项目、工人）直接绑定
  modelValue: string | number | undefined
  options: SelectOption[]
  placeholder?: string
  disabled?: boolean
}>(), { placeholder: '', disabled: false })

const emit = defineEmits<{
  (e: 'update:modelValue', value: string | number | undefined): void
  (e: 'change', value: string | number | undefined): void
}>()

const wrap = ref<HTMLElement | null>(null)
const trigger = ref<HTMLElement | null>(null)
const pop = ref<HTMLElement | null>(null)
const open = ref(false)
const hi = ref(0)
const popStyle = ref<Record<string, string>>({})

const selected = computed(() => props.options.find(o => o.value === props.modelValue))
const selectedLabel = computed(() => selected.value?.label || '')

// position 把选项浮层放到触发按钮下方（空间不够时翻到上方）。
//
// 关键：高度必须按**实际可用空间**收口，不能只给一个固定的 288px。
// 手机上键盘弹出后视口只剩 300~400px，固定的最大高度会让浮层探出屏幕底部，
// 后面的选项永远点不到——这也是「下拉有时选不中」的一个来源。
function position() {
  const el = trigger.value
  if (!el) return
  const r = el.getBoundingClientRect()
  const margin = 8 // 与视口边缘至少留 8px
  const gap = 6 // 与触发按钮的间距
  const vh = window.innerHeight
  const vw = window.innerWidth
  const maxH = 288 // 与 max-h-72 对应（含上下内边距）

  const spaceBelow = vh - r.bottom - gap - margin
  const spaceAbove = r.top - gap - margin
  // 下方放不下整块、且上方确实更宽裕时才向上翻，避免在页面中部来回跳。
  const openUp = spaceBelow < Math.min(maxH, 160) && spaceAbove > spaceBelow
  const avail = Math.max(120, openUp ? spaceAbove : spaceBelow)
  const height = Math.min(maxH, avail)

  // 宽度也收口到视口内，避免宽触发按钮把浮层顶出右边。桌面再加一道上限：
  // 触发按钮被拉满整行时（筛选栏里的 w-full），浮层不能跟着变成一条很长的
  // 横条——粉丝反馈的「下拉菜单太长」就是这种满宽浮层。
  const cap = Math.min(420, vw - margin * 2)
  const triggerW = Math.min(r.width, cap)
  const width = Math.max(triggerW, Math.min(320, vw - margin * 2))
  const left = Math.max(margin, Math.min(r.left, vw - width - margin))

  popStyle.value = openUp
    ? {
        left: `${left}px`,
        // 向上时用 bottom 锚定：浮层底部贴着触发按钮，内容再短也不会浮在半空。
        bottom: `${vh - r.top + gap}px`,
        top: 'auto',
        minWidth: `${triggerW}px`,
        maxWidth: `${width}px`,
        maxHeight: `${height}px`,
      }
    : {
        left: `${left}px`,
        top: `${r.bottom + gap}px`,
        minWidth: `${triggerW}px`,
        maxWidth: `${width}px`,
        maxHeight: `${height}px`,
      }
}

function openMenu() {
  if (props.disabled || props.options.length === 0) return
  hi.value = Math.max(0, props.options.findIndex(o => o.value === props.modelValue))
  open.value = true
  nextTick(() => {
    position()
    // 键盘导航时保证高亮项可见
    const active = pop.value?.children[hi.value] as HTMLElement | undefined
    active?.scrollIntoView({ block: 'nearest' })
  })
}

function close() {
  if (!open.value) return
  open.value = false
}

function toggle() {
  open.value ? close() : openMenu()
}

function move(delta: number) {
  if (props.options.length === 0) return
  hi.value = (hi.value + delta + props.options.length) % props.options.length
  const active = pop.value?.children[hi.value] as HTMLElement | undefined
  active?.scrollIntoView({ block: 'nearest' })
}

function pickHighlighted() {
  const opt = props.options[hi.value]
  if (opt) pick(opt)
}

function pick(opt: SelectOption) {
  close()
  if (opt.value === props.modelValue) return
  emit('update:modelValue', opt.value)
  emit('change', opt.value)
}

function onPointerDown(e: PointerEvent) {
  const t = e.target as Node
  // 选项浮层是 Teleport 到 body 的，不在 wrap 里。只判断 wrap 会把「点选项」当成
  // 「点外面」：本监听挂在 window 的捕获阶段，先于选项自身的 click 执行，
  // 一 pointerdown 就把菜单关掉（v-if 立刻卸载），选项的 click 永远收不到。
  // 这就是「下拉经常点不动」的根因——只有偶尔抢在卸载前点中才会生效。
  if (wrap.value?.contains(t) || pop.value?.contains(t)) return
  close()
}

function onReflow() {
  if (open.value) position()
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && open.value) {
    e.stopPropagation()
    close()
  }
}

window.addEventListener('pointerdown', onPointerDown, true)
window.addEventListener('scroll', onReflow, true)
window.addEventListener('resize', onReflow)
window.addEventListener('keydown', onKeydown)
onBeforeUnmount(() => {
  window.removeEventListener('pointerdown', onPointerDown, true)
  window.removeEventListener('scroll', onReflow, true)
  window.removeEventListener('resize', onReflow)
  window.removeEventListener('keydown', onKeydown)
})
</script>
