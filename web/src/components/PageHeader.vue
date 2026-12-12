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
    <div v-if="$slots.actions" class="flex items-center gap-1.5 sm:gap-2 shrink-0">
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
