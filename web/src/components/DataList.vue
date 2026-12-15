<script setup lang="ts">
import { computed } from 'vue'
import type { ListColumn } from './dataList'

// 全站通用列表：桌面渲染带隔行底色的表格，手机自动切成紧凑卡片。
// 页面只传列定义、数据与单元格插槽，不再各写一套桌面表格 + 手机卡片。
// 列角色：title（卡片标题）/ status（右上状态）/ actions（底部操作）；
// mobile: 'hide' 表示该列只在桌面出现；其余列自动进手机卡片的两列信息区。

const props = withDefaults(
  defineProps<{
    columns: ListColumn[]
    rows: any[]
    rowKey?: string | ((row: any) => string | number)
    loading?: boolean
    loadingText?: string
    emptyText?: string
    zebra?: boolean
  }>(),
  {
    rowKey: 'id',
    loading: false,
    loadingText: '加载中…',
    emptyText: '暂无数据',
    zebra: true,
  }
)

const titleCol = computed(() => props.columns.find((c) => c.role === 'title') || props.columns[0] || ({} as ListColumn))
const statusCol = computed(() => props.columns.find((c) => c.role === 'status'))
const actionsCol = computed(() => props.columns.find((c) => c.role === 'actions'))
const metaCols = computed(() =>
  props.columns.filter(
    (c) => c !== titleCol.value && c !== statusCol.value && c !== actionsCol.value && c.mobile !== 'hide'
  )
)

function keyOf(row: any, i: number): string | number {
  if (typeof props.rowKey === 'function') return props.rowKey(row)
  return row[props.rowKey] != null ? row[props.rowKey] : i
}
</script>

<template>
  <div class="w-full">
    <!-- 桌面：表格 + 隔行底色 -->
    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-sm">
        <thead>
          <tr class="bg-muted/60 text-left text-xs uppercase tracking-wider text-muted-foreground">
            <th
              v-for="c in columns"
              :key="c.key"
              class="whitespace-nowrap px-3 py-2.5 font-semibold sm:px-4"
              :style="{ width: c.width, textAlign: c.align || 'left' }"
            >{{ c.label }}</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(row, i) in rows"
            :key="keyOf(row, i)"
            class="border-t border-border/70 transition-colors hover:bg-muted/50"
            :class="zebra && i % 2 === 1 ? 'bg-muted/25' : ''"
          >
            <td
              v-for="c in columns"
              :key="c.key"
              class="px-3 py-2.5 align-middle sm:px-4"
              :class="[c.class, c.role === 'actions' ? 'whitespace-nowrap text-right' : '']"
              :style="{ textAlign: c.align || (c.role === 'actions' ? 'right' : 'left') }"
            >
              <div v-if="c.role === 'actions'" class="flex flex-wrap justify-end gap-1">
                <slot :name="'cell-' + c.key" :row="row" :index="i" :mobile="false" />
              </div>
              <slot v-else :name="'cell-' + c.key" :row="row" :index="i" :mobile="false">{{ row[c.key] }}</slot>
            </td>
          </tr>
          <tr v-if="loading">
            <td :colspan="columns.length" class="px-4 py-10 text-center text-xs text-muted-foreground">{{ loadingText }}</td>
          </tr>
          <tr v-else-if="!rows.length">
            <td :colspan="columns.length" class="px-4 py-10 text-center text-xs text-muted-foreground">{{ emptyText }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 手机：卡片列表（卡片之间留间距） -->
    <div class="space-y-2 p-2 md:hidden">
      <article v-for="(row, i) in rows" :key="keyOf(row, i)" class="rounded-xl border border-border bg-surface/80 px-3 py-2.5">
        <div class="flex items-start gap-2">
          <div class="min-w-0 flex-1">
            <slot name="mobile-title" :row="row" :index="i" :mobile="true">
              <div class="truncate text-sm font-semibold text-foreground">{{ row[titleCol.key] }}</div>
            </slot>
          </div>
          <div class="max-w-[60%] shrink-0 text-right">
            <slot name="mobile-badge" :row="row" :index="i" :mobile="true">
              <slot v-if="statusCol" :name="'cell-' + statusCol.key" :row="row" :index="i" :mobile="true" />
            </slot>
          </div>
        </div>
        <div v-if="metaCols.length" class="mt-1.5 grid grid-cols-2 gap-x-3 gap-y-1 border-t border-dashed border-border pt-1.5">
          <div v-for="c in metaCols" :key="c.key" class="flex min-w-0 items-baseline gap-1 text-[11px] text-muted-foreground">
            <span class="shrink-0">{{ c.label }}</span>
            <span class="min-w-0 truncate font-semibold text-foreground" :class="c.metric ? 'text-[13px]' : ''">
              <slot :name="'cell-' + c.key" :row="row" :index="i" :mobile="true">{{ row[c.key] }}</slot>
            </span>
          </div>
        </div>
        <div v-if="actionsCol" class="mt-2 flex flex-wrap gap-1.5">
          <slot :name="'cell-' + actionsCol.key" :row="row" :index="i" :mobile="true" />
        </div>
      </article>
      <div v-if="loading" class="py-8 text-center text-xs text-muted-foreground">{{ loadingText }}</div>
      <div v-else-if="!rows.length" class="py-8 text-center text-xs text-muted-foreground">{{ emptyText }}</div>
    </div>
  </div>
</template>
