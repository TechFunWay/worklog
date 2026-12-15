<template>
  <!-- 手机端页头整体收紧：标题 16px、说明 11px、与内容间距 2px，按钮行 1.5px 间隙。
       页头是每页固定要付的「入场成本」，它瘦一圈，一屏就能多露出一条数据。 -->
  <div class="flex flex-wrap items-start justify-between gap-2 sm:gap-3">
    <div class="min-w-0 flex items-start gap-1.5 sm:gap-2">
      <!-- 返回入口：二级页面（如工资条详情）用，避免只能靠侧边栏或浏览器返回 -->
      <slot name="back" />
      <div class="min-w-0">
        <h1 class="text-base sm:text-xl font-display font-bold text-foreground leading-tight">{{ title }}</h1>
        <p v-if="description" class="text-[11px] sm:text-sm text-muted-foreground mt-0.5 sm:mt-1 leading-snug">{{ description }}</p>
      </div>
    </div>
    <!-- 操作按钮在手机端允许换行：按钮多（如考勤页 4 个）时整行放不下会被裁掉右半边，
         桌面端仍保持单行右对齐。 -->
    <div v-if="$slots.actions" class="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-1.5 sm:shrink-0 sm:gap-2">
      <slot name="actions" />
    </div>
  </div>
</template>

<script setup lang="ts">
withDefaults(
  defineProps<{
    title: string
    description?: string
  }>(),
  { description: '' },
)
</script>
