<template>
  <div class="page-container animate-fade-in">
    <PageHeader title="记工" :description="isWorker ? (store.reviewRequired ? '给自己记工：提交后需班组长审核，通过才计入工资' : '给自己记工：点工 / 点时 / 计件 / 休息') : '点工 / 点时 / 计件 / 休息，选人填数，工资自动算'">
      <template #actions>
        <span v-if="isWorker && store.me?.self_worker_name" class="badge bg-brand-500/15 text-brand-600 dark:text-brand-400 !py-2 !px-3 text-xs">
          👷 我是工人 · {{ store.me.self_worker_name }}
        </span>
      </template>
    </PageHeader>

    <!-- 员工提交需审核时先把规则说清楚：审核通过前不计工资 -->
    <div v-if="isWorker && store.reviewRequired" class="rounded-xl border border-amber-400/40 bg-amber-400/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
      你提交的记工需要班组长审核，审核通过后才计入工资；「待审」标记会一直在明细里。
    </div>

    <!-- 工地上下文：切换后当日列表/合计只显示该工地的记录，新记工默认落在这里 -->
    <div class="surface rounded-xl sm:rounded-2xl p-1.5 sm:p-3">
      <div class="flex items-center gap-1.5 min-w-0">
        <span class="shrink-0 text-[11px] sm:text-sm text-muted-foreground">工地</span>
        <!-- SelectMenu 根节点自带 w-full：直接放进这行会把右侧提示压到只剩省略号。
             用外层容器给选择器上限宽度，提示固定不收缩，窄屏时先压缩选择器。 -->
        <div class="min-w-0 w-full max-w-[58%] sm:max-w-xs">
          <SelectMenu v-model="projectFilter" :options="projectFilterOptions" class="!py-1 sm:!py-2 text-[13px] sm:text-sm" />
        </div>
        <span class="ml-auto shrink-0 whitespace-nowrap text-[10px] sm:text-xs text-muted-foreground">{{ projectHint }}</span>
      </div>
    </div>

    <!-- 日期横滑条 -->
    <div class="surface rounded-xl sm:rounded-2xl p-1.5 sm:p-3 max-w-full">
      <div class="flex items-center gap-1 sm:gap-2 min-w-0">
        <button class="btn-ghost !px-2 !py-1 sm:!px-3 sm:!py-2 shrink-0" @click="shiftDays(-7)">‹</button>
        <!-- 角标会向方块上方探出 10px：给滚动条留出上内边距再用负外边距收回，避免被 overflow 裁掉。 -->
        <div class="flex-1 min-w-0 flex gap-1 sm:gap-2 pt-2.5 -mt-2.5 overflow-x-auto no-scrollbar" ref="dateStrip">
          <button
            v-for="d in dateOptions"
            :key="d"
            class="date-chip shrink-0"
            :class="[
              d === selectedDate ? 'date-chip-active' : '',
              d !== selectedDate && dayWorkerCount(d) > 0 ? 'date-chip-recorded' : '',
            ]"
            :aria-label="dateChipLabel(d)"
            :aria-pressed="d === selectedDate"
            :data-worker-count="dayWorkerCount(d)"
            @click="selectDate(d)"
          >
            <span class="text-[9px] sm:text-[10px] opacity-80 leading-none">{{ dayLabel(d) }}</span>
            <span class="mt-0.5 sm:mt-1 text-[15px] sm:text-[16px] font-bold tabular-nums leading-none">{{ d.slice(8) }}</span>
            <!-- 已记人数放在右上角角标里（不占一行、无记录不渲染）；角标压不到星期文字：方块上内边距 6px，角标下沿在 5px 以内。 -->
            <span
              v-if="dayWorkerCount(d) > 0"
              data-count-badge
              class="absolute -top-2.5 -right-1 sm:-right-1.5 inline-flex h-[14px] sm:h-[15px] min-w-[18px] items-center justify-center whitespace-nowrap rounded-full px-1 text-[9px] sm:text-[10px] font-semibold leading-none tabular-nums shadow-sm ring-1 ring-surface"
              :class="d === selectedDate ? 'bg-white text-brand-700' : 'bg-brand-600 text-white dark:bg-brand-300 dark:text-brand-900'"
            >{{ dayWorkerCount(d) }}人</span>
          </button>
        </div>
        <button class="btn-ghost !px-2 !py-1 sm:!px-3 sm:!py-2 shrink-0" @click="shiftDays(7)">›</button>
        <input type="date" class="input-field !w-36 !py-1.5 !px-2 text-sm shrink-0 hidden sm:block" v-model="selectedDate" />
        <!-- 翻页翻远了、选中日已不在可见范围时给一条回程路。桌面放本行，手机放下方日期行，
             避免在 390 宽里再挤窄日期条。 -->
        <button v-if="selectionOutOfWindow" type="button"
                class="hidden sm:inline-flex shrink-0 items-center rounded-lg border border-brand-500/40 bg-brand-500/10 px-2.5 py-1.5 text-xs font-semibold text-brand-600 dark:text-brand-400 whitespace-nowrap"
                aria-label="回到选中日期"
                @click="backToSelected">回到选中日</button>
      </div>
      <div class="sm:hidden mt-2 flex items-center gap-2">
        <input type="date" class="input-field !py-1.5 text-sm flex-1 min-w-0" v-model="selectedDate" />
        <button v-if="selectionOutOfWindow" type="button"
                class="shrink-0 rounded-lg border border-brand-500/40 bg-brand-500/10 px-2.5 py-[7px] text-xs font-semibold text-brand-600 dark:text-brand-400 whitespace-nowrap"
                aria-label="回到选中日期"
                @click="backToSelected">回到选中日</button>
      </div>
    </div>

    <!-- 当日汇总（只含已审核；待审核单独提示，避免工人误以为已算工资） -->
    <div v-if="dayTotalCents > 0" class="surface rounded-2xl px-4 py-2.5 flex items-center justify-between">
      <span class="text-xs sm:text-sm text-muted-foreground">当日{{ projectLabel ? ` · ${projectLabel}` : '' }} 共 {{ dayRecordCount }} 笔</span>
      <span class="text-base sm:text-lg font-extrabold text-brand-600 dark:text-brand-400 tabular-nums font-display">{{ fmtMoney(dayTotalCents) }}</span>
    </div>
    <div v-if="dayPendingCount > 0" class="rounded-2xl border border-amber-400/40 bg-amber-400/10 px-4 py-2.5 flex items-center justify-between gap-2">
      <span class="text-xs sm:text-sm text-amber-700 dark:text-amber-300">待审核 {{ dayPendingCount }} 笔（通过后才计入工资）</span>
      <span class="text-sm font-bold text-amber-700 dark:text-amber-300 tabular-nums">{{ fmtMoney(dayPendingCents) }}</span>
    </div>

    <!-- 工人出勤列表：桌面行 / 手机独立卡片两套并存 -->
    <div class="surface rounded-2xl overflow-hidden">
      <div v-if="rows.length === 0" class="empty-state">
        <p>还没有工人，先去 <RouterLink to="/admin/workers" class="text-brand-600 font-semibold">添加工人</RouterLink> 吧</p>
      </div>
      <template v-else>
        <!-- 桌面：行内操作 -->
        <div class="hidden md:block divide-y divide-border">
          <div v-for="row in rows" :key="row.id" class="p-3 sm:p-4 flex items-center gap-2.5 sm:gap-3">
            <div class="w-10 h-10 sm:w-11 sm:h-11 rounded-full flex items-center justify-center text-white font-bold shrink-0"
                 :class="row.record_count > 0 ? 'bg-brand-gradient' : 'bg-muted-foreground/40'">
              {{ row.name.charAt(0) }}
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span class="font-semibold text-foreground truncate">{{ row.name }}</span>
                <span v-if="row.worker_no" class="badge bg-brand-500/10 text-brand-600 dark:text-brand-400 !px-1.5 !py-0 text-[10px]">{{ row.worker_no }}</span>
                <span v-if="row.status === 'archived'" class="badge bg-muted text-muted-foreground">已归档</span>
                <span v-if="row.pending_count" class="badge bg-amber-400/15 text-amber-600 dark:text-amber-300">待审 {{ row.pending_count }}</span>
                <span v-if="row.rejected_count" class="badge bg-red-500/10 text-red-500">驳回 {{ row.rejected_count }}</span>
              </div>
              <div v-if="row.record_count > 0" class="text-xs text-muted-foreground mt-0.5">
                <span v-if="row.days !== '0'">点工 {{ row.days }} 天</span>
                <span v-if="row.hours !== '0'"> · 点时 {{ row.hours }} 时</span>
                <span v-if="row.pieces !== '0'"> · 计件 {{ row.pieces }}</span>
                <span v-if="hasRest(row)"> · 休</span>
                <span v-if="row.days === '0' && row.hours === '0' && row.pieces === '0' && hasRest(row)">休息</span>
                <span v-if="rowSubsidyCents(row) > 0"> · 含补贴 {{ fmtMoney(rowSubsidyCents(row)) }}</span>
                <span v-if="rowDeductCents(row) > 0"> · 含扣款 {{ fmtMoney(rowDeductCents(row)) }}</span>
              </div>
              <div v-else class="text-xs text-muted-foreground mt-0.5">
                日薪 {{ fmtMoney(row.daily_wage_cents) }} · 时薪 {{ fmtMoney(row.hourly_wage_cents) }}
              </div>
            </div>
            <div class="text-right shrink-0 mr-1" v-if="row.record_count > 0">
              <div class="font-bold text-foreground tabular-nums text-sm">{{ fmtMoney(row.amount_cents) }}</div>
            </div>
            <div class="flex gap-1.5 shrink-0">
              <button v-if="row.record_count > 0 || row.pending_count || row.rejected_count" class="btn-ghost !px-2 !py-1.5 sm:!px-3 sm:!py-2 text-xs" @click="openEditor(row)">详情</button>
              <button class="btn-ghost !px-2 !py-1.5 sm:!px-3 sm:!py-2 text-xs whitespace-nowrap"
                      :disabled="isQuickPending(row.id)" @click="quickRecord(row)">
                {{ isQuickPending(row.id) ? '记工中…' : '一键记工' }}
              </button>
              <button class="btn-brand !px-2 !py-1.5 sm:!px-3 sm:!py-2 text-xs whitespace-nowrap" @click="openEditor(row)">+ 记工</button>
            </div>
          </div>
        </div>

        <!-- 手机：独立卡片，操作按钮内联在卡片内一行可见 -->
        <div class="md:hidden p-1.5 space-y-1">
          <div v-for="row in rows" :key="row.id" class="rounded-lg border border-border bg-surface/80 px-2.5 py-1.5 space-y-1">
            <div class="flex items-center gap-1.5">
              <div class="w-8 h-8 rounded-full flex items-center justify-center text-white text-xs font-bold shrink-0"
                   :class="row.record_count > 0 ? 'bg-brand-gradient' : 'bg-muted-foreground/40'">
                {{ row.name.charAt(0) }}
              </div>
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5">
                  <span class="font-semibold text-foreground truncate">{{ row.name }}</span>
                  <span v-if="row.worker_no" class="badge bg-brand-500/10 text-brand-600 dark:text-brand-400 !px-1.5 !py-0 text-[10px]">{{ row.worker_no }}</span>
                  <span v-if="row.status === 'archived'" class="badge bg-muted text-muted-foreground !px-1.5 !py-0 text-[10px]">已归档</span>
                  <span v-if="row.pending_count" class="badge bg-amber-400/15 text-amber-600 dark:text-amber-300 !px-1.5 !py-0 text-[10px]">待审 {{ row.pending_count }}</span>
                  <span v-if="row.rejected_count" class="badge bg-red-500/10 text-red-500 !px-1.5 !py-0 text-[10px]">驳回 {{ row.rejected_count }}</span>
                </div>
                <div v-if="row.record_count > 0" class="mt-0.5 text-[11px] leading-snug text-muted-foreground">
                  <span v-if="row.days !== '0'">点工 {{ row.days }} 天</span>
                  <span v-if="row.hours !== '0'"> · 点时 {{ row.hours }} 时</span>
                  <span v-if="row.pieces !== '0'"> · 计件 {{ row.pieces }}</span>
                  <span v-if="hasRest(row)"> · 休</span>
                  <span v-if="rowSubsidyCents(row) > 0"> · 含补贴 {{ fmtMoney(rowSubsidyCents(row)) }}</span>
                  <span v-if="rowDeductCents(row) > 0"> · 含扣款 {{ fmtMoney(rowDeductCents(row)) }}</span>
                </div>
                <div v-else class="mt-0.5 truncate text-[11px] text-muted-foreground">
                  日薪 {{ fmtMoney(row.daily_wage_cents) }} · 时薪 {{ fmtMoney(row.hourly_wage_cents) }}
                </div>
              </div>
              <span v-if="row.record_count > 0" class="shrink-0 text-sm font-bold tabular-nums text-foreground">{{ fmtMoney(row.amount_cents) }}</span>
            </div>
            <div class="flex gap-1">
              <button v-if="row.record_count > 0 || row.pending_count || row.rejected_count" class="btn-ghost flex-1 !px-2 !py-1 text-xs" @click="openEditor(row)">详情</button>
              <button class="btn-ghost flex-1 !px-2 !py-1 text-xs whitespace-nowrap"
                      :disabled="isQuickPending(row.id)" @click="quickRecord(row)">
                {{ isQuickPending(row.id) ? '记工中…' : '一键记工' }}
              </button>
              <button class="btn-brand flex-1 !px-2 !py-1 text-xs whitespace-nowrap" @click="openEditor(row)">+ 记工</button>
            </div>
          </div>
        </div>
      </template>
    </div>

    <!-- 录入抽屉 -->
    <Modal v-model="editorOpen" :title="editingWorker ? `给 ${editingWorker.name} 记工 · ${selectedDate}` : ''">
     <!-- 分组之间用分隔线 + 上内边距隔开：整块表单原来只有 10px 行距、无分隔，
          看起来糊成一团。分组顺序：类型 → 日期与数量 → 计件 → 工地与单价 → 备注 → 更多选项。 -->
      <!-- 每个分组是一张独立小卡片：浅底色 + 左侧色条 + 组标题，
           组与组之间留明显间距，避免整块表单糊成一片。 -->
      <div class="space-y-1.5 sm:space-y-4">
        <!-- 类型切换 -->
        <div class="grid grid-cols-3 sm:grid-cols-6 gap-1 sm:gap-1.5 sm:gap-2">
          <button v-for="t in types" :key="t.value"
                  class="min-w-0 rounded-lg border px-1 py-1 text-[11px] sm:rounded-xl sm:py-2 sm:text-xs font-semibold transition-all"
                  :class="form.type === t.value ? 'bg-brand-gradient text-white border-transparent shadow-glow' : 'border-border text-muted-foreground hover:bg-muted'"
                  @click="form.type = t.value as any; onTypeChange()">
            <div class="text-sm leading-tight sm:text-base">{{ t.icon }}</div>{{ t.label }}
          </button>
        </div>

        <!-- 日期与数量并排，常见「简单记一笔」不必滚动；多天连记时日期交给月历。 -->
        <div class="group-card">
          <div class="group-title"><span class="group-dot bg-brand-500"></span>时间与数量</div>
          <div class="space-y-1 sm:space-y-2">
          <div class="grid grid-cols-2 gap-2 items-end">
            <div v-if="!multiDay || editingId" :class="['rest', 'hour2day_split'].includes(form.type) ? 'col-span-2' : ''">
              <label class="mb-0.5 block text-[11px] font-medium text-foreground sm:mb-1 sm:text-xs">日期</label>
              <input type="date" v-model="selectedDate" class="input-field !py-1.5 !text-base sm:!py-2 sm:!text-sm" />
            </div>
            <div v-if="form.type === 'hour2day_split'" class="col-span-2">
              <div class="grid grid-cols-2 gap-2">
                <div>
                  <label class="mb-0.5 block text-[11px] font-medium text-foreground sm:mb-1 sm:text-xs">正常工时</label>
                  <input v-model="form.normal_hours" type="text" inputmode="decimal" class="input-field !py-1.5 text-base tabular-nums sm:!py-2" placeholder="如 8" @input="ruleTouched = true" />
                </div>
                <div>
                  <label class="mb-0.5 block text-[11px] font-medium text-foreground sm:mb-1 sm:text-xs">加班工时</label>
                  <input v-model="form.overtime_hours" type="text" inputmode="decimal" class="input-field !py-1.5 text-base tabular-nums sm:!py-2" placeholder="如 4，可填 0" @input="ruleTouched = true" />
                </div>
              </div>
              <p class="mt-1 text-[10px] leading-snug text-brand-600 dark:text-brand-400">
                正常 {{ splitDays.normalDays }} 天 + 加班 {{ splitDays.overtimeDays }} 天 = 合计 {{ splitDays.totalDays }} 天
              </p>
            </div>
            <div v-else-if="form.type !== 'rest'" :class="multiDay && !editingId ? 'col-span-2' : ''">
              <label class="mb-0.5 flex items-baseline justify-between gap-1 text-[11px] font-medium text-foreground sm:mb-1 sm:text-xs">
                <span>{{ quantityLabel }}</span>
                <span v-if="form.type === 'hour2day' && selectedShiftRule" class="truncate text-[10px] font-normal text-brand-600 dark:text-brand-400">
                  = {{ convertedDays.toFixed(4).replace(/\.?0+$/, '') }} 天
                </span>
              </label>
              <div class="flex items-center gap-1.5">
                <button class="btn-ghost !px-2.5 !py-1.5 text-base sm:!px-3 sm:!py-2" @click="stepQuantity(-1)">−</button>
                <input v-model="form.quantity" type="text" inputmode="decimal"
                       class="input-field !py-1.5 text-center text-base font-bold tabular-nums sm:!py-2" placeholder="0" />
                <button class="btn-ghost !px-2.5 !py-1.5 text-base sm:!px-3 sm:!py-2" @click="stepQuantity(1)">＋</button>
              </div>
            </div>
          </div>
          <div v-if="form.type === 'day'" class="grid grid-cols-3 gap-1.5">
            <button class="btn-ghost !py-1 !text-[11px] leading-tight" @click="form.quantity = '1'">整天</button>
            <button class="btn-ghost !py-1 !text-[11px] leading-tight" @click="form.quantity = '0.5'">半天</button>
            <button class="btn-ghost !py-1 !text-[11px] leading-tight" @click="form.quantity = '1.5'">一天半</button>
          </div>

          <!-- 小时折天：班次属于「时间」概念，放在这一组；
               选中后实时显示「工时 ÷ 基数 = 折合天数」，避免记完才发现算错。 -->
          <div v-if="form.type === 'hour2day' || form.type === 'hour2day_split'" class="space-y-0.5">
            <SelectMenu v-if="form.type === 'hour2day_split'" v-model="form.rule_id" :options="workRuleOptions" class="w-full" @change="applyShiftPrice" />
            <SelectMenu v-else v-model="form.shift_rule_id" :options="shiftRuleOptions" class="w-full" @change="applyShiftPrice" />
            <!-- 两种工时类型的规则来源不同：工时统计用「规则中心」的工时折算规则，
                 折天用「班次规则」；提示必须分别指对页面，否则用户会去错地方。 -->
            <p v-if="form.type === 'hour2day_split' && workRules.length === 0" class="text-[11px] leading-snug text-amber-600 dark:text-amber-400">
              还没有工时折算规则，请先到「规则中心」新建「工时折算」规则（如正常 8 小时 = 1 天）。
            </p>
            <p v-else-if="form.type === 'hour2day' && shiftRules.length === 0" class="text-[11px] leading-snug text-amber-600 dark:text-amber-400">
              还没有班次规则，请先到「班次规则」页添加（如白班 8 小时 = 1 天）。
            </p>
            <p v-else-if="form.type === 'hour2day_split' && selectedWorkRule" class="text-[10px] leading-tight text-muted-foreground">
              正常 {{ (selectedWorkRule.params as any).hours_per_day }}h=1天 · 加班 {{ (selectedWorkRule.params as any).overtime_hours_per_day || (selectedWorkRule.params as any).hours_per_day }}h=1天 · {{ roundingLabel((selectedWorkRule.params as any).rounding_mode || 'ceil') }}
            </p>
            <p v-else-if="selectedShiftRule?.overtime_after_hours" class="text-[10px] leading-tight text-muted-foreground">
              超 {{ selectedShiftRule.overtime_after_hours }} 小时算加班
            </p>
          </div>
          </div>
        </div>

        <!-- 工地与单价：计件项目也归到这一组，都属于「这笔工怎么算钱」 -->
        <div class="group-card">
          <div class="group-title"><span class="group-dot bg-emerald-500"></span>工地与单价</div>
          <div class="space-y-1.5 sm:space-y-2">
          <!-- 计件项目 -->
          <div v-if="form.type === 'piece'">
            <label class="mb-0.5 block text-[11px] font-medium text-foreground sm:mb-1.5 sm:text-sm">计件项目</label>
            <SelectMenu v-model="form.piece_item_id" :options="pieceItemOptions" class="w-full" @change="applyDefaultPrice" />
          </div>


          <!-- 工地与单价并排；员工/休息时工地独占一行。
               两列都用 flex-col + 标签固定行高：SelectMenu 外层是 inline-block，
               直接并排会多出一层行盒（54px vs 38px），控件顶部对不齐。
               底部说明只在单价列有，用 mt-auto 让控件基线一致、说明挂在下方。 -->
          <div class="grid grid-cols-2 gap-2 items-start">
            <div class="flex min-w-0 flex-col" :class="form.type === 'rest' || isWorker ? 'col-span-2' : ''">
              <label class="mb-0.5 block h-4 text-[11px] font-medium leading-4 text-foreground sm:mb-1 sm:h-[18px] sm:text-xs sm:leading-[18px]">工地（选填）</label>
              <SelectMenu v-model="form.project_id" :options="projectOptions" class="w-full" @change="onProjectChange" />
            </div>
            <div v-if="form.type !== 'rest' && !isWorker" class="flex min-w-0 flex-col">
              <label class="mb-0.5 block h-4 text-[11px] font-medium leading-4 text-foreground sm:mb-1 sm:h-[18px] sm:text-xs sm:leading-[18px]">单价（元）</label>
              <input v-model="priceInput" type="text" inputmode="decimal" class="input-field !py-1.5 !text-base tabular-nums sm:!py-2 sm:!text-sm" placeholder="0.00" @input="priceTouched = true" />
              <p v-if="priceSourceText" class="mt-0.5 text-[10px] leading-tight text-muted-foreground">{{ priceSourceText }}</p>
            </div>
          </div>
          <p v-if="form.type !== 'rest' && isWorker" class="rounded-lg bg-muted px-2.5 py-1.5 text-[11px] leading-snug text-muted-foreground">
            员工不能手动改单价，系统按工人档案或计件项目单价自动计算。
          </p>

          <!-- 月薪工提示：自动折算日薪 + 缺勤扣款口径 -->
          <div v-if="isMonthlyWorker && form.type === 'day' && priceSource === 'monthly'"
               class="rounded-lg bg-brand-500/10 border border-brand-500/20 px-2.5 py-1.5 text-[11px] leading-snug text-brand-700 dark:text-brand-300">
            月薪 {{ fmtMoney(editingWorker?.monthly_wage_cents ?? 0) }}，单价已按当月天数折算日薪；缺勤一天不记工即扣一天折算日薪。
          </div>
          </div>
        </div>

        <!-- 备注：原来藏在「更多选项」里，常用却要多点一次，改为常显。 -->
        <div class="group-card">
          <div class="group-title"><span class="group-dot bg-sky-500"></span>备注</div>
          <label class="mb-0.5 block text-[11px] font-medium text-foreground sm:mb-1 sm:text-xs">备注（选填）</label>
          <input v-model="form.note" type="text" class="input-field !py-1.5 !text-base sm:!py-2 sm:!text-sm" placeholder="如：加班、雨天停工半天" />
        </div>

        <!-- 高级选项默认收起：常见「简单记一笔」一屏就能完成。
             备注已移到上面常显，这里只剩补贴与扣款，按钮文字用品牌色提示可展开。 -->
        <div class="group-card !space-y-1.5 sm:!py-3">
          <div class="grid grid-cols-2 gap-2">
            <button type="button"
                    class="flex min-w-0 items-center justify-center gap-1 rounded-lg border border-border bg-surface/60 px-2 py-1.5 text-[11px] font-semibold text-brand-600 dark:text-brand-400 sm:rounded-xl sm:py-2"
                    :class="editingId ? 'col-span-2' : ''"
                    @click="moreOpen = !moreOpen">
              <span>{{ moreOpen ? '▾' : '▸' }}</span>
              <span class="truncate">更多选项（补贴/扣款）</span>
            </button>
            <button v-if="!editingId" type="button"
                    class="flex min-w-0 items-center justify-center gap-1 rounded-lg border border-border bg-surface/60 px-2 py-1.5 text-[11px] font-semibold text-brand-600 dark:text-brand-400 sm:rounded-xl sm:py-2"
                    @click="toggleMultiDayMode">
              <span>{{ multiDay ? '▾' : '▸' }}</span>
              <span class="truncate">多天连记</span>
            </button>
          </div>

          <template v-if="moreOpen">
            <!-- 补贴 / 扣款（仅老板与组长） -->
            <div v-if="form.type !== 'rest' && !isWorker" class="rounded-xl border border-border bg-surface/60 dark:bg-surface/5 px-2.5 py-2 space-y-1.5">
              <div class="flex items-center gap-1">
                <span class="shrink-0 text-[11px] font-semibold text-muted-foreground">补贴</span>
                <button v-for="c in subsidyChips" :key="c.key" type="button"
                        class="min-h-9 flex-1 min-w-0 rounded-lg px-1 text-[11px] font-semibold border transition-all"
                        :class="subsidyPick === c.value ? 'bg-brand-gradient text-white border-transparent' : 'border-border text-muted-foreground hover:bg-muted'"
                        @click="pickSubsidy(c.value)">
                  {{ c.label }}
                </button>
              </div>
              <div v-if="subsidyPick === 'custom'" class="grid grid-cols-2 gap-2">
                <div class="min-w-0">
                  <label class="mb-1 block text-[11px] text-muted-foreground">补贴金额（元）</label>
                  <input v-model="subsidyInput" type="text" inputmode="decimal"
                         class="input-field !px-2.5 !py-2 text-sm tabular-nums" placeholder="0.00" />
                </div>
                <div class="min-w-0">
                  <label class="mb-1 block text-[11px] text-muted-foreground">补贴说明（选填）</label>
                  <input v-model="form.subsidy_note" type="text" maxlength="40" class="input-field !px-2.5 !py-2 text-sm" placeholder="如：饭补15+车补10" />
                </div>
              </div>
              <p v-if="subsidyHintText" class="text-[11px] leading-snug text-muted-foreground">{{ subsidyHintText }}</p>

              <button type="button" class="flex min-h-9 items-center gap-1 text-xs font-semibold text-muted-foreground" @click="deductOpen = !deductOpen">
                <span class="text-[10px]">{{ deductOpen ? '▾' : '▸' }}</span>
                扣款（迟到 / 损坏 / 罚款）
                <span v-if="deductCents > 0" class="badge bg-red-500/10 text-red-500 !px-1.5 !py-0 text-[10px]">-{{ fmtMoney(deductCents) }}</span>
              </button>
              <div v-if="deductOpen" class="grid grid-cols-2 gap-2">
                <div class="min-w-0">
                  <label class="mb-1 block text-[11px] text-muted-foreground">扣款金额（元）</label>
                  <input v-model="deductInput" type="text" inputmode="decimal"
                         class="input-field !px-2.5 !py-2 text-sm tabular-nums" placeholder="0.00" />
                </div>
                <p class="self-center text-[11px] leading-snug text-muted-foreground">扣款大于工钱时保存会被拒绝，可改记借支或在结算里调整。</p>
              </div>
            </div>

          </template>
        </div>

        <!-- 多天连记：月历多选（按月翻页、标出当天已有记工，跨月也能连选） -->
        <div v-if="!editingId && multiDay" class="mt-2">
          <MonthMultiPicker v-model="multiDays" :worker-id="editingWorker?.id ?? null" />
        </div>

        <!-- 金额预览压缩成一行合计 + 一行小字拆解，避免把弹窗拉长。 -->
        <div class="rounded-lg bg-muted px-3 py-0.5 sm:rounded-xl sm:py-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-[11px] text-muted-foreground sm:text-xs">
              {{ form.type === 'rest' ? '休息不计工资' : previewDays > 1 ? `共 ${previewDays} 天合计` : '本次应得' }}
            </span>
            <span class="text-base font-extrabold text-brand-600 dark:text-brand-400 font-display tabular-nums sm:text-lg">
              {{ fmtMoney(form.type === 'rest' ? 0 : previewTotalCents) }}
            </span>
          </div>
          <div v-if="form.type !== 'rest' && (previewSubsidyCents > 0 || previewDeductCents > 0)"
               class="mt-0.5 text-[10px] leading-tight text-muted-foreground">
            工钱 {{ fmtMoney(previewWageCents) }}
            <span v-if="previewSubsidyCents > 0" class="text-emerald-600 dark:text-emerald-400"> + 补贴 {{ fmtMoney(previewSubsidyCents) }}</span>
            <span v-if="previewDeductCents > 0" class="text-red-500"> - 扣款 {{ fmtMoney(previewDeductCents) }}</span>
          </div>
        </div>

        <div class="flex gap-1.5 sm:gap-2 sm:pt-1">
          <button v-if="editingId" class="btn-ghost flex-1 !px-2 !text-[13px] !text-red-500 sm:!px-4 sm:!text-sm" @click="askDeleteRecord(editingId)">删除</button>
          <button class="btn-ghost flex-1 !px-2 !text-[13px] whitespace-nowrap sm:!px-4 sm:!text-sm" @click="editorOpen = false">取消</button>
          <button v-if="!editingId" class="btn-ghost flex-1 !px-2 !text-[13px] whitespace-nowrap sm:!px-4 sm:!text-sm" :disabled="saving" @click="saveRecord(true)">
            <span class="sm:hidden">再记一笔</span>
            <span class="hidden sm:inline">确认并再记一笔</span>
          </button>
          <button class="btn-brand flex-1 !px-2 !text-[13px] whitespace-nowrap sm:!px-4 sm:!text-sm" :disabled="saving" @click="saveRecord(false)">{{ editingId ? '保存修改' : '确认记工' }}</button>
        </div>

        <!-- 当日已有记录：默认收起，只留一行摘要，避免把弹窗撑到需要滚动。 -->
        <div v-if="editingWorker && editingWorker.records.length > 0" class="border-t border-border pt-1.5 sm:pt-2">
          <button type="button" class="flex w-full items-center justify-between gap-2 text-left"
                  :aria-expanded="recordsOpen"
                  @click="recordsOpen = !recordsOpen">
            <span class="min-w-0 truncate text-[11px] font-semibold text-muted-foreground sm:text-xs">
              当日已有 {{ editingWorker.records.length }} 笔 · {{ fmtMoney(editingWorker.amount_cents) }}
              <span v-if="editingWorker.pending_count" class="text-amber-600 dark:text-amber-300"> · 待审 {{ editingWorker.pending_count }}</span>
            </span>
            <span class="shrink-0 text-[11px] font-semibold text-brand-600 dark:text-brand-400">
              {{ recordsOpen ? '收起' : '查看/修改' }}
            </span>
          </button>
          <div v-if="recordsOpen" class="mt-1.5 divide-y divide-border">
            <div v-for="r in editingWorker.records" :key="r.id" role="button" tabindex="0"
                 class="w-full flex items-center justify-between py-1.5 text-left cursor-pointer rounded-lg focus-visible:outline-none focus-visible:ring-4 focus-visible:ring-brand-500/30"
                 :aria-label="`${TYPE_LABELS[r.type]} ${recordQuantityLabel(r)}，编辑这条记录`"
                 @click="editRecord(r)"
                 @keydown.enter.prevent="editRecord(r)"
                 @keydown.space.prevent="editRecord(r)">
              <span class="text-sm text-foreground min-w-0">
                <span class="badge bg-muted text-muted-foreground mr-1.5">{{ TYPE_LABELS[r.type] }}</span>
                <span v-if="r.status === 'pending'" class="badge bg-amber-400/15 text-amber-600 dark:text-amber-300 mr-1.5">待审</span>
                <span v-else-if="r.status === 'rejected'" class="badge bg-red-500/10 text-red-500 mr-1.5">驳回</span>
                {{ recordQuantityLabel(r) }}
                <span v-if="r.piece_name" class="text-muted-foreground">· {{ r.piece_name }}</span>
                <span v-if="(r.subsidy_cents ?? 0) > 0" class="badge bg-brand-500/10 text-brand-600 dark:text-brand-400 !px-1.5 !py-0 text-[10px] mr-1.5" :title="r.subsidy_note || ''">含补贴 {{ fmtMoney(r.subsidy_cents) }}</span>
                <span v-if="(r.deduct_cents ?? 0) > 0" class="badge bg-red-500/10 text-red-500 !px-1.5 !py-0 text-[10px] mr-1.5">含扣款 {{ fmtMoney(r.deduct_cents) }}</span>
                <span v-if="r.status === 'rejected' && r.review_note" class="block text-[11px] text-red-400 truncate">{{ r.review_note }}</span>
              </span>
              <span class="flex items-center gap-1.5 shrink-0">
                <span class="text-sm font-semibold tabular-nums" :class="r.id === editingId ? 'text-brand-600' : ''">{{ fmtMoney(r.amount_cents) }}</span>
                <button v-if="canDeleteRecord(r)" type="button" aria-label="删除这条记录" class="p-2 -mr-1.5 text-red-400 hover:text-red-500 transition-colors" @click.stop="askDeleteRecord(r.id!)">
                  <svg class="w-4.5 h-4.5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" /></svg>
                </button>
              </span>
            </div>
          </div>
        </div>
      </div>
    </Modal>

    <ConfirmDialog v-model="deleteConfirmOpen" title="删除记录" message="删除后当日合计、月度统计与工资都会同步更新。确定删除这条记录？" confirm-text="删除" confirm-type="danger" @confirm="removeRecord" />
    <ConfirmDialog v-model="dupOpen" title="这些日期已有记工" :message="dupMessage" confirm-text="仍然记工" @confirm="confirmDupSave" />

    <Toast :message="toastMsg" :type="toastType" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, nextTick, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import PageHeader from '../components/PageHeader.vue'
import SelectMenu from '../components/SelectMenu.vue'
import Modal from '../components/Modal.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Toast from '../components/Toast.vue'
import MonthMultiPicker from '../components/MonthMultiPicker.vue'
import {
  recordsByDate, getRecordDayCounts, createRecord, updateRecord, deleteRecord, getEffectivePrice, getAttendance,
  listWorkers, listProjects, listPieceItems, listShiftRules,
  type DayWorkerRow, type WorkRecord, type RecordInput, type Project, type PieceItem, type ShiftRule,
  type EffectivePrice, type PriceSource, type SubsidySource,
  MAX_SUBSIDY_CENTS,
} from '../api/worklog'
import { fmtMoney, TYPE_LABELS, todayStr, addDays, yuanToCents } from '../utils/format'
import {
  isProjectFilterAvailable, parseProjectFilter, readLastProjectFilter, saveLastProjectFilter,
  type ProjectFilter,
} from '../utils/project-filter'
import { useWorklogStore } from '../stores/worklog'
import { computeSplitDays, roundingLabel } from '../utils/hour2day'
import { listRules, type BusinessRule } from '../api/rules'

const store = useWorklogStore()
const route = useRoute()
const isWorker = computed(() => store.isWorker)

// 从考勤表点日期进来时带 ?date=YYYY-MM-DD，记工页要直接落在那一天；
// 之前忽略了这个参数，所以粉丝反馈“点日期记工没反应、还停在今天”。
const DATE_RE = /^\d{4}-\d{2}-\d{2}$/
function queryDate(): string {
  const raw = typeof route.query.date === 'string' ? route.query.date : ''
  return DATE_RE.test(raw) ? raw : ''
}

const rows = ref<DayWorkerRow[]>([])
const projects = ref<Project[]>([])
// 工地上下文：'' 全部工地 / 'none' 未分工地 / 数字 指定工地
const projectFilter = ref<ProjectFilter>('')
// 一键记工进行中的工人（同一工人请求中禁用按钮，防连点重复记工）
const quickPending = ref<Record<number, boolean>>({})
// 下拉选项：计件项目带单价提示，工地含「不选」空值项
const pieceItemOptions = computed(() => [
  { value: '', label: '请选择' },
  ...pieceItems.value.map(p => ({ value: p.id as number, label: `${p.name}（${p.unit} · ${fmtMoney(p.unit_price_cents)}/${p.unit}）` })),
])
const projectOptions = computed(() => [
  { value: '', label: '不选' },
  ...projects.value.map(p => ({ value: p.id as number, label: p.name })),
])
// 班次选项：标签直接写清「多少小时算一天」，选的时候不用再查配置。
const shiftRuleOptions = computed(() => [
  { value: '', label: '请选择班次' },
  ...shiftRules.value.map(r => ({
    value: r.id as number,
    label: `${r.name}（正常 ${r.hours_per_day}h=1天${r.overtime_hours_per_day ? ` / 加班 ${r.overtime_hours_per_day}h=1天` : ''} / ${roundingLabel(r.rounding_mode || 'ceil')}）`,
  })),
])
const workRuleOptions = computed(() => [
  { value: '', label: '请选择工时规则' },
  ...workRules.value.map(r => ({ value: r.id, label: `${r.name}（${r.scope_type} / 优先级 ${r.priority} / ${roundingLabel((r.params as any).rounding_mode || 'ceil')}）` })),
  ...(editingRuleFallback.value && !workRules.value.some(r => r.id === editingRuleFallback.value?.id)
    ? [{ value: editingRuleFallback.value.id, label: `${editingRuleFallback.value.name}（历史记录快照）` }]
    : []),
])
// 工地上下文切换器的选项
const projectFilterOptions = computed(() => [
  { value: '', label: '全部工地' },
  { value: 'none', label: '未分工地' },
  ...projects.value.map(p => ({ value: p.id as number, label: p.name })),
])
// 当前工地上下文的名字（全部工地时为空，汇总文案里不显示）
const projectLabel = computed(() => {
  if (projectFilter.value === '') return ''
  if (projectFilter.value === 'none') return '未分工地'
  return projects.value.find(p => p.id === projectFilter.value)?.name || `工地 #${projectFilter.value}`
})
// 上下文提示：全部工地时一键记工会落到「上次工地」，措辞不能写成「该工地」。
const projectHint = computed(() => {
  if (projectFilter.value === '') return '一键记工默认上次工地'
  if (projectFilter.value === 'none') return '记工默认不分工地'
  return '记工默认记到该工地'
})
const pieceItems = ref<PieceItem[]>([])
const selectedDate = ref(queryDate() || todayStr())
const editorOpen = ref(false)
const editingWorker = ref<DayWorkerRow | null>(null)
const editingId = ref<number | null>(null)
const editingUpdatedAt = ref<string | null>(null)
const saving = ref(false)
const toastMsg = ref('')
const toastType = ref<'success' | 'error'>('success')
const dateStrip = ref<HTMLElement | null>(null)
// 删除确认（替代原生 confirm）：deleteTargetId 为待删记录，确认后由 removeRecord 执行
const deleteConfirmOpen = ref(false)
const deleteTargetId = ref<number | null>(null)

const types = [
  { value: 'day', label: '点工', icon: '📅' },
  { value: 'hour', label: '点时', icon: '⏱️' },
  { value: 'hour2day', label: '折天', icon: '🕗' },
  { value: 'hour2day_split', label: '工时', icon: '🧮' },
  { value: 'piece', label: '计件', icon: '📦' },
  { value: 'rest', label: '休息', icon: '🛌' },
]

const form = ref({
  type: 'day' as 'day' | 'hour' | 'hour2day' | 'hour2day_split' | 'piece' | 'rest',
  quantity: '1',
  normal_hours: '',
  overtime_hours: '0',
  rule_id: '' as number | '',
  project_id: '' as number | '',
  piece_item_id: '' as number | '',
  shift_rule_id: '' as number | '',
  note: '',
  subsidy_note: '',
})
const priceInput = ref('')
// 班次规则（小时折天用）：进入记工页时拉一次，弹窗里选班次。
const shiftRules = ref<ShiftRule[]>([])
const workRules = ref<BusinessRule[]>([])
const editingRuleFallback = ref<BusinessRule | null>(null)
// 单价来源：project_worker 工地单独价 / project 工地默认价 / monthly 月薪折算 /
// worker 工人日薪时薪 / none 未设置；record = 编辑已有记录时保留的原记录单价。
const priceSource = ref<PriceSource | 'record'>('none')
// 自动带价请求序号：连续切工地/类型时只认最后一次响应，避免旧价覆盖新价。
let priceSeq = 0
// 用户是否手动改过单价：异步取价返回得晚时，不覆盖用户已经输入的价（手动填价最高优先）。
const priceTouched = ref(false)
// ---- 补贴 / 扣款（v0.6.0，仅老板与组长可填）----
// 补贴做成一行快捷 chip：无 / ¥10 / ¥15 / ¥20 / 自定义。
// 默认值来自后端 effective-price 的 subsidy_cents（工地单独 > 工地默认 > 工人档案），
// 与单价不同：补贴是「与数量无关的一笔钱」，只有数量 ≥ 1 才自动带（半天默认不带）。
const SUBSIDY_PRESETS = [1000, 1500, 2000]
const subsidyPick = ref<'none' | number | 'custom'>('none')
const subsidyInput = ref('')
const deductOpen = ref(false)
const deductInput = ref('')
// 用户是否动过补贴：没动过就不传 subsidy_cents，交给服务端按默认链带出；
// 动过（含选「无」）就显式传值，避免「我以为会自动带/自动不带」。
const subsidyTouched = ref(false)
const defaultSubsidyCents = ref(0)
const subsidySource = ref<SubsidySource>('none')
// 编辑已有记录时后端算好的纯工钱：数量与单价没改过就直接用它，不再前端乘算
const wageSnapshot = ref<{ qty: number; priceCents: number; wageCents: number; ruleKey?: string } | null>(null)
const ruleTouched = ref(false)

const subsidyChips = computed(() => [
  { key: 'none', value: 'none' as const, label: '无' },
  ...SUBSIDY_PRESETS.map((c) => ({ key: `p${c}`, value: c, label: `¥${c / 100}` })),
  { key: 'custom', value: 'custom' as const, label: '自定义' },
])

// 补贴来源的一层名字（与单价来源小字同一套措辞）
const subsidySourceLabel = computed(() => {
  switch (subsidySource.value) {
    case 'project_worker': return '该工人单独补贴'
    case 'project': return '工地默认补贴'
    case 'worker': return '工人档案默认补贴'
    default: return ''
  }
})

function pickSubsidy(v: 'none' | number | 'custom') {
  subsidyTouched.value = true
  subsidyPick.value = v
  // 切到自定义时用默认补贴占位，老板通常只是要在默认基础上改个数
  if (v === 'custom' && subsidyInput.value.trim() === '' && defaultSubsidyCents.value > 0) {
    subsidyInput.value = (defaultSubsidyCents.value / 100).toFixed(2)
  }
}

// 用后端带回来的默认补贴对齐 chip（用户动过就不覆盖）
function syncSubsidyPick() {
  if (subsidyTouched.value) return
  // 计件不自动带补贴（服务端同口径）
  const d = form.value.type === 'piece' ? 0 : defaultSubsidyCents.value
  if (d <= 0) {
    subsidyPick.value = 'none'
    subsidyInput.value = ''
  } else if (SUBSIDY_PRESETS.includes(d)) {
    subsidyPick.value = d
    subsidyInput.value = ''
  } else {
    subsidyPick.value = 'custom'
    subsidyInput.value = (d / 100).toFixed(2)
  }
}

function resetSubsidyState() {
  subsidyPick.value = 'none'
  subsidyInput.value = ''
  deductOpen.value = false
  deductInput.value = ''
  subsidyTouched.value = false
  defaultSubsidyCents.value = 0
  subsidySource.value = 'none'
  wageSnapshot.value = null
}

// 这一笔实际带多少补贴（分）：与提交口径、服务端口径保持一致——
// 没手动动过补贴时，数量 <1（半天）不自动带，预览也就不能算进去。
const subsidyCents = computed(() => {
  if (isWorker.value || form.value.type === 'rest') return 0
  const pick = subsidyPick.value
  let cents = 0
  if (pick === 'custom') cents = Math.max(0, yuanToCents(subsidyInput.value || '0') ?? 0)
  else if (typeof pick === 'number') cents = pick
  if (cents <= 0) return 0
  if (!subsidyTouched.value && (parseFloat(form.value.quantity) || 0) < 1) return 0
  return cents
})

const deductCents = computed(() => {
  if (isWorker.value || form.value.type === 'rest') return 0
  return Math.max(0, yuanToCents(deductInput.value || '0') ?? 0)
})

// 预览与提示用的「自动带出」说明：没手动改过、且默认补贴 > 0 时解释钱是哪儿来的
const subsidyHintText = computed(() => {
  if (isWorker.value || form.value.type === 'rest' || form.value.type === 'piece') return ''
  const q = parseFloat(form.value.quantity) || 0
  if (defaultSubsidyCents.value <= 0 || subsidySourceLabel.value === '') return ''
  if (q < 1 && !subsidyTouched.value) {
    return `${subsidySourceLabel.value} ${fmtMoney(defaultSubsidyCents.value)}/出勤日，半天默认不带，需要可手动加`
  }
  if (!subsidyTouched.value && subsidyPick.value !== 'none') {
    return `${subsidySourceLabel.value} ${fmtMoney(defaultSubsidyCents.value)}/出勤日，已按默认带出`
  }
  return ''
})

const multiDay = ref(false)
const multiDays = ref<string[]>([])
// 高级选项默认收起，常见记一笔保持一屏；需要补贴/扣款/备注时再展开。
const moreOpen = ref(false)
// 当日已有记录列表默认收起（弹窗一屏优先），点摘要行展开。
const recordsOpen = ref(false)

// 打开多天连记时把当前日期预选上，少点一次；关闭时清空，避免残留影响单日记工。
function toggleMultiDayMode() {
  multiDay.value = !multiDay.value
  if (multiDay.value) {
    if (!multiDays.value.includes(selectedDate.value)) multiDays.value = [selectedDate.value]
  } else {
    multiDays.value = []
  }
}

const dateOptions = ref<string[]>([])

// 日期窗口 15 天。粉丝反馈：点任何一天，选中日都会被重新摆到正中间、日历跟着左右滚
// ——根因是每次加载都把窗口「以选中日为圆心」重建。现在窗口只在必要时（首次、或
// 选中的日期已经不在窗口内）才重建，平时点日期只换高亮，列表不重排、不滚动。
function rebuildDateOptions(anchor?: string) {
  const base = anchor || selectedDate.value
  dateOptions.value = Array.from({ length: 15 }, (_, i) => addDays(base, i - 7))
}

// 保证选中日落在窗口里；已经在窗口内就什么都不做（这是不跳动的前提）。
function ensureDateInWindow() {
  if (!dateOptions.value.length || !dateOptions.value.includes(selectedDate.value)) {
    rebuildDateOptions()
  }
}

function dayLabel(d: string) {
  const today = todayStr()
  if (d === today) return '今天'
  if (d === addDays(today, 1)) return '明天'
  if (d === addDays(today, -1)) return '昨天'
  const date = new Date(d + 'T00:00:00')
  return ['周日', '周一', '周二', '周三', '周四', '周五', '周六'][date.getDay()]
}

// 每日已记工人数：日期条只展示人数，不在点击某天时重复请求——
// 只在日期窗口、工地上下文变化或记工增删改后重新拉。
const dayWorkerCounts = ref<Record<string, number>>({})
let dayCountsSeq = 0
function dayWorkerCount(d: string): number {
  return dayWorkerCounts.value[d] || 0
}
function dateChipLabel(d: string): string {
  const n = dayWorkerCount(d)
  return n > 0 ? `${d} ${dayLabel(d)}，已记 ${n} 人` : `${d} ${dayLabel(d)}，暂无记工`
}
async function loadDayCounts() {
  const dates = dateOptions.value
  if (!dates.length) {
    dayWorkerCounts.value = {}
    return
  }
  const seq = ++dayCountsSeq
  const start = dates[0]
  const end = dates[dates.length - 1]
  const pid = projectFilter.value === '' ? undefined : projectFilter.value
  try {
    const res = await getRecordDayCounts({ start, end, project_id: pid })
    if (seq !== dayCountsSeq) return
    if (res.data?.code !== 0) {
      dayWorkerCounts.value = {}
      return
    }
    const next: Record<string, number> = {}
    for (const row of res.data.data?.days || []) {
      if (row.worker_count > 0) next[row.date] = row.worker_count
    }
    dayWorkerCounts.value = next
  } catch {
    if (seq !== dayCountsSeq) return
    // 标记拉不到不挡住记工，只是不显示人数与底色；绝不用过期窗口/工地的旧数字。
    dayWorkerCounts.value = {}
  }
}

const quantityLabel = computed(() => {
  if (form.value.type === 'day') return '天数（0.5 步进）'
  if (form.value.type === 'hour') return '小时数（0.25 步进）'
  if (form.value.type === 'hour2day') return '工时（小时）'
  if (form.value.type === 'hour2day_split') return '正常工时'
  return '件数'
})

const stepSize = computed(() => (form.value.type === 'day' ? 0.5 : form.value.type === 'hour' ? 0.25 : 1))

function stepQuantity(dir: number) {
  const cur = parseFloat(form.value.quantity) || 0
  const next = Math.max(0, +(cur + dir * stepSize.value).toFixed(2))
  form.value.quantity = String(next)
}

function onTypeChange() {
  wageSnapshot.value = null
  ruleTouched.value = true
  // 切点工/点时后按当前工地重新带价（工地单独价/默认价优先），失败回退本地默认算法
  applyEffectivePrice(true)
  if (form.value.type === 'rest') form.value.quantity = '0'
  else if (form.value.type === 'piece' && form.value.quantity === '1') form.value.quantity = '100'
  else if (form.value.type === 'hour2day' || form.value.type === 'hour2day_split') {
    if (form.value.type === 'hour2day_split') {
      if (!form.value.rule_id && workRules.value.length > 0) form.value.rule_id = workRules.value[0].id
      const base = parseFloat((selectedWorkRule.value?.params as any)?.hours_per_day || '') || 0
      if (base > 0 && (!form.value.normal_hours || form.value.normal_hours === '1')) form.value.normal_hours = String(base)
      if (!form.value.overtime_hours) form.value.overtime_hours = '0'
    } else {
      if (!form.value.shift_rule_id && shiftRules.value.length > 0) form.value.shift_rule_id = shiftRules.value[0].id
      const base = parseFloat(selectedShiftRule.value?.hours_per_day || '') || 0
      if (base > 0 && (form.value.quantity === '1' || form.value.quantity === '100')) form.value.quantity = String(base)
    }
  }
}

function onProjectChange() {
  applyEffectivePrice(true)
}

// 本地默认价（接口不可用时的回退）：月薪折算日薪 / 工人日薪 / 时薪 / 计件项目单价。
// 选班次后按日单价带价：小时折天用日薪口径，不换算时薪。
async function applyShiftPrice() {
  ruleTouched.value = true
  await applyDefaultPrice()
}

function applyDefaultPrice() {
  if (!editingWorker.value) return
  const w = editingWorker.value
  // 小时折天按日薪口径：与点工同一套带价逻辑（月薪折算 > 工人日薪）。
  if (form.value.type === 'day' || form.value.type === 'hour2day' || form.value.type === 'hour2day_split') {
    // 月薪工：按记工日期所在月的天数折算日薪（缺勤不记工即自然扣款）
    if (w.monthly_wage_cents && w.monthly_wage_cents > 0) {
      priceInput.value = (monthlyDailyCents(w.monthly_wage_cents, selectedDate.value) / 100).toFixed(2)
      priceSource.value = 'monthly'
    } else if (w.daily_wage_cents && w.daily_wage_cents > 0) {
      priceInput.value = (w.daily_wage_cents / 100).toFixed(2)
      priceSource.value = 'worker'
    } else {
      priceInput.value = ''
      priceSource.value = 'none'
    }
  } else if (form.value.type === 'hour') {
    if (w.hourly_wage_cents && w.hourly_wage_cents > 0) {
      priceInput.value = (w.hourly_wage_cents / 100).toFixed(2)
      priceSource.value = 'worker'
    } else {
      priceInput.value = ''
      priceSource.value = 'none'
    }
  } else if (form.value.type === 'piece') {
    const p = pieceItems.value.find((x) => x.id === Number(form.value.piece_item_id))
    priceInput.value = p?.unit_price_cents ? (p.unit_price_cents / 100).toFixed(2) : ''
    priceSource.value = 'none'
  }
}

// 按「工地单独价 > 工地默认价 > 工人月薪折算/日薪/时薪」取该工人在此工地、此日期的生效价，
// 填入单价框。接口失败（旧后端/网络问题）时回退本地默认算法，绝不阻塞记工。
// force=false（打开弹窗时）不覆盖用户已手动输入的价；切工地/类型时 force=true 重新带价。
async function applyEffectivePrice(force = false) {
  const w = editingWorker.value
  if (!w?.id) return
  if (form.value.type === 'piece') {
    // 计件单价来自计件项目，与工地无关；补贴也不自动带（服务端同口径）
    defaultSubsidyCents.value = 0
    subsidySource.value = 'none'
    syncSubsidyPick()
    applyDefaultPrice()
    return
  }
  if (form.value.type === 'rest') return
  const seq = ++priceSeq
  try {
    const res = await getEffectivePrice({
      worker_id: w.id,
      project_id: form.value.project_id === '' ? undefined : Number(form.value.project_id),
      date: selectedDate.value,
    })
    if (seq !== priceSeq) return
    if (res.data?.code !== 0 || !res.data.data) {
      if (!force && priceTouched.value) return
      throw new Error(res.data?.message || '取价失败')
    }
    const p = res.data.data as EffectivePrice
    // 默认补贴与单价同一条覆盖链一起带回来（计件在上面已 return，不会自动带）。
    // 注意：这一步不受「用户手改过单价」影响——补贴默认值是按当前工地/日期算的，
    // 不刷新会让预览与实际提交的口径分叉。
    defaultSubsidyCents.value = p.subsidy_cents ?? 0
    subsidySource.value = defaultSubsidyCents.value > 0 ? (p.subsidy_source ?? 'none') : 'none'
    syncSubsidyPick()
    if (!force && priceTouched.value) return
    // 小时折天按**日薪**取价：它的单价语义就是「一天的工钱」，
    // 不能落到下面的时薪分支，否则 300 元日薪会变成 38 元时薪。
    if (form.value.type === 'day' || form.value.type === 'hour2day' || form.value.type === 'hour2day_split') {
      if (p.daily_wage_cents > 0) {
        priceInput.value = (p.daily_wage_cents / 100).toFixed(2)
        priceSource.value = p.daily_source
      } else {
        priceInput.value = ''
        priceSource.value = 'none'
      }
    } else {
      if (p.hourly_wage_cents > 0) {
        priceInput.value = (p.hourly_wage_cents / 100).toFixed(2)
        priceSource.value = p.hourly_source
      } else {
        priceInput.value = ''
        priceSource.value = 'none'
      }
    }
  } catch {
    if (seq !== priceSeq) return
    // 后端不可用（旧版本/网络）时退到档案级默认补贴，只影响提示与预览，
    // 提交仍不传 subsidy_cents，最终口径由服务端算。
    const fallback = w.subsidy_cents ?? 0
    defaultSubsidyCents.value = fallback
    subsidySource.value = fallback > 0 ? 'worker' : 'none'
    syncSubsidyPick()
    if (!force && priceTouched.value) return
    applyDefaultPrice()
  }
}

// 价格输入框下方小字：说明这个单价从哪一层来的，用户知道不填/改动之后是什么口径。
const priceSourceText = computed(() => {
  if (form.value.type === 'rest') return ''
  if (priceSource.value === 'record') return '当前记录单价，可手动修改'
  if (form.value.type === 'piece') return '计件项目单价'
  switch (priceSource.value) {
    case 'project_worker': return '工地单价（该工人）'
    case 'project': return '工地默认单价'
    case 'monthly': return '工人月薪折算'
    // 小时折天用的也是日薪口径，提示不能写成「工人时薪」否则会让人以为算错。
    case 'worker': return form.value.type === 'hour' ? '工人时薪' : '工人日薪'
    default: return ''
  }
})

// 月薪折算日薪（分）：月薪 ÷ 当月实际天数，四舍五入（与后端 dailyFromMonthly 同口径）。
function monthlyDailyCents(monthlyCents: number, date: string): number {
  return Math.round(monthlyCents / daysInMonthOf(date))
}

// 某日期所在月份的实际天数（与后端 daysInMonthOf 同口径）
function daysInMonthOf(date: string): number {
  const d = new Date(date + 'T00:00:00')
  return new Date(d.getFullYear(), d.getMonth() + 1, 0).getDate()
}

const isMonthlyWorker = computed(() => !!editingWorker.value?.monthly_wage_cents)

// 单笔纯工钱（分）：优先用后端算好的 wage_cents（编辑且数量/单价都没改时），
// 否则退化成「数量 × 单价」一次乘法——不再逐日累加，避免浮点累积误差。
// 小时折天：当前选中班次的折算基数（小时/天）。
const selectedShiftRule = computed(() => {
  const id = form.value.shift_rule_id
  if (!id) return null
  return shiftRules.value.find(r => r.id === id) || null
})
const selectedWorkRule = computed(() => {
  const id = form.value.rule_id
  if (!id) return null
  return workRules.value.find(r => r.id === id) || (editingRuleFallback.value?.id === id ? editingRuleFallback.value : null)
})

// 折合天数 = 工时 ÷ 折算基数（界面展示保留 4 位，金额计算用未截断的值）。
const convertedDays = computed(() => {
  if (form.value.type !== 'hour2day') return 0
  const hours = parseFloat(form.value.quantity) || 0
  const base = parseFloat(selectedShiftRule.value?.hours_per_day || '') || 0
  if (base <= 0 || hours <= 0) return 0
  return hours / base
})

const splitDays = computed(() => {
  if (form.value.type !== 'hour2day_split') return { normalDays: 0, overtimeDays: 0, totalDays: 0 }
  const params = selectedWorkRule.value?.params as any
  const normalBase = params?.hours_per_day || '0'
  const overtimeBase = params?.overtime_hours_per_day || normalBase
  return computeSplitDays(form.value.normal_hours, form.value.overtime_hours, normalBase, overtimeBase, params?.rounding_mode || 'ceil')
})

const currentRuleKey = computed(() => {
  if (form.value.type !== 'hour2day_split') return ''
  const params = selectedWorkRule.value?.params as any
  return [form.value.rule_id, params?.hours_per_day, params?.overtime_hours_per_day || params?.hours_per_day, params?.rounding_mode || 'ceil'].join(':')
})

const wageOneCents = computed(() => {
  const q = form.value.type === 'hour2day_split'
    ? (parseFloat(form.value.normal_hours) || 0) + (parseFloat(form.value.overtime_hours) || 0)
    : parseFloat(form.value.quantity) || 0
  const price = Math.round((parseFloat(priceInput.value) || 0) * 100)
  const snap = wageSnapshot.value
  if (snap && Math.abs(snap.qty - q) < 1e-9 && snap.priceCents === price && (form.value.type !== 'hour2day_split' || !ruleTouched.value)) return snap.wageCents
  // 小时折天按「折合天数 × 日单价」，不按工时 × 单价。
  if (form.value.type === 'hour2day') {
    const days = convertedDays.value
    if (days <= 0) return 0
    return Math.round(days * price)
  }
  if (form.value.type === 'hour2day_split') {
    return splitDays.value.totalDays * price
  }
  return Math.round(q * price)
})

const previewDays = computed(() => Math.max(1, multiDays.value.length))

const previewWageCents = computed(() => {
  // 月薪工多天连记：月薪 × 天数 ÷ 当月天数，小数先乘除、最后只取整一次，
  // 保证「记满整月 = 月薪」（与后端逐日折算相比少一份四舍五入抖动）。
  const w = editingWorker.value
  if (previewDays.value > 1 && isMonthlyWorker.value && form.value.type === 'day' && w?.monthly_wage_cents && priceSource.value === 'monthly') {
    const q = parseFloat(form.value.quantity) || 0
    return Math.round((w.monthly_wage_cents * q * previewDays.value) / daysInMonthOf(selectedDate.value))
  }
  return wageOneCents.value * previewDays.value
})
const previewSubsidyCents = computed(() => subsidyCents.value * previewDays.value)
const previewDeductCents = computed(() => deductCents.value * previewDays.value)
// 合计 = 工钱 + 补贴 − 扣款（全整数加减；服务端 recordAmountCents 同一不变式）
const previewTotalCents = computed(() => previewWageCents.value + previewSubsidyCents.value - previewDeductCents.value)

const dayTotalCents = computed(() => rows.value.reduce((s, r) => s + r.amount_cents, 0))
const dayRecordCount = computed(() => rows.value.reduce((s, r) => s + r.record_count, 0))
const dayPendingCount = computed(() => rows.value.reduce((s, r) => s + (r.pending_count || 0), 0))
const dayPendingCents = computed(() => rows.value.reduce((s, r) => s + (r.pending_amount_cents || 0), 0))

// 记工该落到哪个工地：优先当前上下文；全部工地时用「上次工地」；
// 未分工地上下文或没有有效的上次工地时为 null（不分工地）。
function resolveRecordProjectId(): number | null {
  if (typeof projectFilter.value === 'number') return projectFilter.value
  if (projectFilter.value === 'none') return null
  const last = readLastProjectFilter()
  return typeof last === 'number' && projects.value.some(p => p.id === last) ? last : null
}

// 当日数据加载：带工地上下文；seq 丢弃过期响应，快速切日期时不会串数据。
let dayLoadSeq = 0
async function loadDay() {
  ensureDateInWindow()
  const seq = ++dayLoadSeq
  const pid = projectFilter.value === '' ? undefined : projectFilter.value
  try {
    const res = await recordsByDate(selectedDate.value, pid)
    if (seq !== dayLoadSeq) return
    if (res.data?.code === 0) rows.value = res.data.data.workers
  } catch {}
}

function selectDate(d: string) {
  selectedDate.value = d
}

// 日期或工地上下文变化都重新加载当日数据（同一 tick 内合并为一次请求）
watch([selectedDate, projectFilter], loadDay)
// 工地上下文写回 localStorage（选「全部工地」时保留上次的具体工地）
watch(projectFilter, (v) => saveLastProjectFilter(v))
// 切工地先清掉旧数字，避免新上下文还没回来时短暂显示别的工地人数。
watch(projectFilter, () => { dayWorkerCounts.value = {} })
// 日期窗口（翻页、点「回到选中日」）或工地上下文变化时刷新每日人数。
watch([dateOptions, projectFilter], loadDayCounts)

// 已在记工页时再从考勤表点另一个日期（同路由仅 query 变化），组件不会重建，
// 需要监听 query 同步过去。
watch(() => route.query.date, (value) => {
  const raw = typeof value === 'string' ? value : ''
  if (DATE_RE.test(raw) && raw !== selectedDate.value) selectedDate.value = raw
})

// 从考勤表点日期进来时会带 ?project=<id|none>：同步工地上下文。
// 没带或解析不了时保持当前上下文（不把用户手动选的工地冲掉）。
watch(() => route.query.project, (value) => {
  const p = parseProjectFilter(value)
  if (p === '') return
  if (p !== projectFilter.value) projectFilter.value = p
})

// 选中日是否已被翻出窗口（此时弹出「回到选中日」，否则那一行不留占位）
const selectionOutOfWindow = computed(() =>
  dateOptions.value.length > 0 && !dateOptions.value.includes(selectedDate.value),
)

// 回到选中日：以选中日为圆心重建窗口，并把它滚到可视区中间。
// 这是用户主动点的按钮，所以允许滚动；点日期本身仍然不会滚动。
async function backToSelected() {
  rebuildDateOptions()
  await nextTick()
  const strip = dateStrip.value
  const el = strip?.querySelector('.date-chip-active') as HTMLElement | null
  if (!strip || !el) return
  const target = el.offsetLeft - (strip.clientWidth - el.clientWidth) / 2
  try {
    strip.scrollTo({ left: Math.max(0, target), behavior: 'smooth' })
  } catch {
    strip.scrollLeft = Math.max(0, target)
  }
}

// 左右箭头 = 翻动日期条本身（往前/往后看一周），
// **不改变选中的日期**：粉丝反馈「点箭头选中一直跑到中间」是不对的，
// 选中只应由点击具体日期触发。所以这里只平移窗口，选中日原地不动。
function shiftDays(delta: number) {
  if (!dateOptions.value.length) {
    rebuildDateOptions()
    return
  }
  dateOptions.value = dateOptions.value.map(d => addDays(d, delta))
}

watch([selectedDate, () => form.value.project_id], () => {
  if (editorOpen.value && form.value.type === 'hour2day_split') void loadWorkRules()
})

async function loadWorkRules() {
  try {
    const projectId = resolveRecordProjectId()
    const res = await listRules({ rule_type: 'shift_conversion', enabled: true, date: selectedDate.value, project_id: projectId ?? undefined, worker_id: editingWorker.value?.id })
    if (res.data?.code === 0) workRules.value = res.data.data?.rules || []
  } catch {}
}

function openEditor(row: DayWorkerRow) {
  editingWorker.value = row
  editingRuleFallback.value = null
  void loadWorkRules()
  editingId.value = null
  editingUpdatedAt.value = null
  // 工地默认当前上下文；全部工地时用上次记过的工地，没有则留空
  form.value = { type: 'day', quantity: '1', normal_hours: '', overtime_hours: '0', rule_id: '', project_id: resolveRecordProjectId() ?? '', piece_item_id: '', shift_rule_id: '', note: '', subsidy_note: '' }
  ruleTouched.value = false
  priceInput.value = ''
  priceSource.value = 'none'
  priceTouched.value = false
  multiDay.value = false
  multiDays.value = []
  moreOpen.value = false
  recordsOpen.value = false
  resetSubsidyState()
  // 按当前工地自动带价（工地单独价/默认价优先，失败回退工人日薪/月薪折算）
  applyEffectivePrice()
  editorOpen.value = true
}

function isQuickPending(id?: number): boolean {
  return id != null && !!quickPending.value[id]
}

// 一键记工：按当前工地 + 点工 1 天 + 工人默认单价直接记一笔，不弹窗。
// 不传 unit_price_cents，由服务端按日薪/月薪折算自动算钱。
async function quickRecord(row: DayWorkerRow) {
  const id = row.id
  if (id == null || quickPending.value[id]) return
  quickPending.value = { ...quickPending.value, [id]: true }
  try {
    const res = await createRecord({
      worker_id: id,
      date: selectedDate.value,
      type: 'day',
      quantity: '1',
      project_id: resolveRecordProjectId(),
      note: '',
    })
    const amount = res.data?.data?.amount_cents
    const status = res.data?.data?.status
    toast(status === 'pending'
      ? `已提交：${row.name} · 点工 1 天 · 等班组长审核`
      : `已一键记工：${row.name} · 点工 1 天 · ${fmtMoney(amount)}`)
    await loadDay()
    await loadDayCounts()
  } catch (e: any) {
    const msg = e.response?.data?.message || '记工失败，请稍后重试'
    toast(`${msg}，可点『+ 记工』手动填写单价`, 'error')
  } finally {
    const next = { ...quickPending.value }
    delete next[id]
    quickPending.value = next
  }
}

function hasRest(row: DayWorkerRow): boolean {
  return row.records.some((r) => r.type === 'rest')
}

// 当日列表里的补贴/扣款标记：只在真有值时出现，没有就一行都不加（手机端省行数）。
function rowSubsidyCents(row: DayWorkerRow): number {
  return row.records.reduce((s, r) => s + (r.subsidy_cents ?? 0), 0)
}
function rowDeductCents(row: DayWorkerRow): number {
  return row.records.reduce((s, r) => s + (r.deduct_cents ?? 0), 0)
}

// 员工只能改自己「待审」的记录；已审核的由班组长处理。
function canEditRecord(r: WorkRecord): boolean {
  return !isWorker.value || r.status === 'pending'
}
function canDeleteRecord(r: WorkRecord): boolean {
  return !isWorker.value || r.status === 'pending' || r.status === 'rejected'
}

// 编辑旧记录时，只有「工钱为 0、合计为正、且没有补贴/扣款」才把合计当作工钱兜底。
// 0 工钱 + 补贴/扣款是合法新记录，不能把含补贴/扣款的金额误显示成纯工钱。
function recordQuantityLabel(r: WorkRecord): string {
  if (r.type === 'hour2day_split') return `正常${r.normal_hours || 0}h+加班${r.overtime_hours || 0}h=${r.total_days || 0}天`
  if (r.type === 'hour2day') return `${r.quantity} 小时`
  return `${r.quantity}${r.type === 'day' ? ' 天' : r.type === 'hour' ? ' 时' : ' 件'}`
}

function recordWageCents(r: Pick<WorkRecord, 'wage_cents' | 'amount_cents' | 'subsidy_cents' | 'deduct_cents'>): number {
  const wage = r.wage_cents ?? 0
  if (r.wage_cents === 0 && (r.amount_cents ?? 0) > 0 && (r.subsidy_cents ?? 0) === 0 && (r.deduct_cents ?? 0) === 0) {
    return r.amount_cents ?? 0
  }
  return wage
}

function editRecord(r: WorkRecord) {
  if (!canEditRecord(r)) {
    toast('该记工已审核，不能修改；请联系班组长', 'error')
    return
  }
  editingId.value = r.id!
  editingUpdatedAt.value = r.updated_at || null
  if (r.type === 'hour2day_split' && (r.rule_id || r.shift_rule_id)) {
    editingRuleFallback.value = {
      id: r.rule_id ?? -r.shift_rule_id!, rule_type: 'shift_conversion', name: r.shift_rule_name || '历史工时规则', scope_type: 'global', scope_id: null, team_id: null,
      params: { hours_per_day: Number(r.normal_hours_per_day || 0), overtime_hours_per_day: r.overtime_hours_per_day ? Number(r.overtime_hours_per_day) : null, rounding_mode: r.rounding_mode || 'ceil' } as any,
      priority: 0, effective_from: '', effective_to: '', enabled: false, version: r.rule_version || 1, source_shift_rule_id: r.shift_rule_id || null, created_at: '', updated_at: '',
    }
  } else {
    editingRuleFallback.value = null
  }
  form.value = {
    type: r.type as any,
    quantity: r.type === 'hour2day_split' ? '' : r.quantity,
    normal_hours: r.normal_hours || '0',
    overtime_hours: r.overtime_hours || '0',
    rule_id: r.rule_id ?? (r.shift_rule_id ? -r.shift_rule_id : ''),
    project_id: r.project_id ?? '',
    piece_item_id: r.piece_item_id ?? '',
    shift_rule_id: r.shift_rule_id ?? '',
    note: r.note || '',
    subsidy_note: r.subsidy_note || '',
  }
  priceInput.value = (r.unit_price_cents / 100).toFixed(2)
  priceTouched.value = false
  // 编辑已有记录：保留原单价，不刷成工地价；用户切点工/点时类型时才重新带价
  priceSource.value = r.type === 'rest' ? 'none' : 'record'
  // 补贴/扣款按记录里存的值回填，并标记为「已填」——保存时显式回传，
  // 不能被工地默认值悄悄改掉（老记录没有这两个字段，自然回落到 0/无）。
  resetSubsidyState()
  const sub = r.subsidy_cents ?? 0
  if (sub > 0) {
    subsidyPick.value = SUBSIDY_PRESETS.includes(sub) ? sub : 'custom'
    if (subsidyPick.value === 'custom') subsidyInput.value = (sub / 100).toFixed(2)
  }
  const ded = r.deduct_cents ?? 0
  if (ded > 0) deductInput.value = (ded / 100).toFixed(2)
  subsidyTouched.value = true
  ruleTouched.value = false
  wageSnapshot.value = {
    qty: parseFloat(r.quantity) || 0,
    priceCents: r.unit_price_cents,
    wageCents: recordWageCents(r),
    ruleKey: r.type === 'hour2day_split' ? [r.shift_rule_id, r.normal_hours_per_day, r.overtime_hours_per_day, r.rounding_mode].join(':') : undefined,
  }
}

function toast(msg: string, type: 'success' | 'error' = 'success') {
  toastMsg.value = msg
  toastType.value = type
  setTimeout(() => (toastMsg.value = ''), 3000)
}

// 记工前查重：这些日期若已有该工人的记工，先确认再记，避免重复记账（与月历上的 ✓ 标记配套）。
const dupOpen = ref(false)
const dupDates = ref<string[]>([])
let pendingSave: { keepOpen: boolean } | null = null
const dupMessage = computed(() => {
  const ds = dupDates.value.map(d => d.slice(5)).join('、')
  return '以下日期 ' + ds + ' 已经有该工人的记工记录。继续保存会再记一笔（同一天允许多笔），确定要记吗？'
})

async function findExistingDates(workerId: number, dates: string[]): Promise<string[]> {
  const months = [...new Set(dates.map(d => d.slice(0, 7)))]
  const hit: string[] = []
  for (const ym of months) {
    const [y, m] = ym.split('-').map(Number)
    try {
      const res = await getAttendance({ worker_id: workerId, year: y, month: m })
      const cells: { date: string; record_count: number }[] = res.data?.code === 0 ? (res.data.data?.cells || []) : []
      const set = new Set(cells.filter(c => c.record_count > 0).map(c => c.date))
      for (const d of dates) if (set.has(d)) hit.push(d)
    } catch {
      // 查不到就不拦，交给人判断（服务端本身允许同一天多笔）
    }
  }
  return hit
}

function confirmDupSave() {
  const p = pendingSave
  pendingSave = null
  dupOpen.value = false
  if (p) void saveRecord(p.keepOpen, true)
}

async function saveRecord(keepOpen: boolean, skipDupCheck = false) {
  if (!editingWorker.value) return
  const isRest = form.value.type === 'rest'
  const isSplit = form.value.type === 'hour2day_split'
  const priceCents = isRest ? 0 : Math.round((parseFloat(priceInput.value) || 0) * 100)
  if (isSplit) {
    if (!form.value.rule_id) return toast('请选择工时规则', 'error')
    const normal = Number(form.value.normal_hours)
    const overtime = Number(form.value.overtime_hours || 0)
    if (!Number.isFinite(normal) || !Number.isFinite(overtime) || normal < 0 || overtime < 0 || normal + overtime <= 0) return toast('请填写正确的正常工时和加班工时', 'error')
    if (splitDays.value.totalDays <= 0) return toast('当前工时不足一个计工单位，请调整工时或取整方式', 'error')
  } else if (!isRest && (!form.value.quantity || parseFloat(form.value.quantity) <= 0)) {
    return toast('请填写数量', 'error')
  }
  if (!isRest && isWorker.value && priceCents <= 0) {
    return toast('你的工人档案还没有设置单价，请联系班组长设置日薪/时薪', 'error')
  }
  if (!isRest && !isWorker.value && priceCents <= 0) return toast('请填写单价', 'error')
  if (form.value.type === 'piece' && !form.value.piece_item_id) return toast('请选择计件项目', 'error')
  if (!isRest && !isWorker.value) {
    // 元 → 分 解析失败（多小数位、字母等）要当场说，否则会被静默当成 0 记上去
    if (subsidyPick.value === 'custom' && subsidyInput.value.trim() && yuanToCents(subsidyInput.value) === null) {
      return toast('补贴金额格式不对，最多两位小数，如 15 或 15.50', 'error')
    }
    if (deductInput.value.trim() && yuanToCents(deductInput.value) === null) {
      return toast('扣款金额格式不对，最多两位小数，如 20 或 20.50', 'error')
    }
    if (subsidyCents.value > MAX_SUBSIDY_CENTS) return toast('补贴单笔不能超过 100 万元', 'error')
    if (deductCents.value > MAX_SUBSIDY_CENTS) return toast('扣款单笔不能超过 100 万元', 'error')
    // 扣穿（应得合计 < 0）服务端会直接拒绝，前端先挡住并说清该走哪条路
    if (wageOneCents.value + subsidyCents.value - deductCents.value < 0) {
      return toast('扣款大于工钱，请改用借支或在结算里记调整项', 'error')
    }
  }
  const targetDates = !editingId.value && multiDay.value && multiDays.value.length > 0
    ? multiDays.value
    : [selectedDate.value]
  // 新记工前查一次重；编辑已有记录不查（改的是同一条）。
  if (!skipDupCheck && !editingId.value && !isSplit && editingWorker.value?.id) {
    const dup = await findExistingDates(editingWorker.value.id, targetDates)
    if (dup.length) {
      dupDates.value = dup
      pendingSave = { keepOpen }
      dupOpen.value = true
      return
    }
  }
  saving.value = true
  const dates = targetDates
  let ok = 0
  let pendingSaved = 0
  const savedDates: string[] = []
  try {
    for (const d of dates) {
      const payload: RecordInput = {
        worker_id: editingWorker.value.id!,
        date: d,
        type: form.value.type,
        unit_price_cents: priceCents,
        project_id: form.value.project_id === '' ? null : Number(form.value.project_id),
        piece_item_id: form.value.piece_item_id === '' ? null : Number(form.value.piece_item_id),
        note: form.value.note,
        expected_updated_at: editingId.value ? editingUpdatedAt.value || undefined : undefined,
      }
      if (isSplit) {
        payload.normal_hours = form.value.normal_hours
        payload.overtime_hours = form.value.overtime_hours || '0'
        if (editingId.value && Number(form.value.rule_id) < 0) payload.shift_rule_id = -Number(form.value.rule_id)
        else payload.rule_id = Number(form.value.rule_id)
      } else {
        payload.quantity = isRest ? '0' : form.value.quantity
        payload.shift_rule_id = form.value.type === 'hour2day' && form.value.shift_rule_id !== '' ? Number(form.value.shift_rule_id) : null
      }
      // 补贴/扣款：员工不传（服务端也会强制清零）；老板/组长没动过补贴时同样不传，
      // 让服务端按「工地单独 > 工地默认 > 工人档案」带出，前端不重复实现这条链。
      if (!isRest && !isWorker.value) {
        if (subsidyTouched.value) payload.subsidy_cents = subsidyCents.value
        if (subsidyCents.value > 0 && form.value.subsidy_note.trim()) payload.subsidy_note = form.value.subsidy_note.trim()
        if (deductCents.value > 0) payload.deduct_cents = deductCents.value
      }
      if (editingId.value) {
        await updateRecord(editingId.value, payload)
        savedDates.push(d)
        toast('修改成功')
      } else {
        const created = await createRecord(payload)
        if (created.data?.data?.status === 'pending') pendingSaved++
        savedDates.push(d)
        ok++
      }
    }
    // 记住实际记到的工地：下次开记工弹窗 / 一键记工默认用它
    const savedProjectId = form.value.project_id === '' ? null : Number(form.value.project_id)
    if (savedProjectId) saveLastProjectFilter(savedProjectId)
    if (!editingId.value) {
      if (keepOpen) {
        toast(pendingSaved > 0 ? '已提交，等班组长审核，可继续记一笔' : `已记录，可继续记一笔`)
        if (!isSplit) form.value.quantity = form.value.type === 'rest' ? '0' : form.value.quantity
        multiDays.value = []
        // 扣款多是「就这一笔」的事（迟到/损坏），连记下一笔时不带过去，免得手滑重复扣；
        // 补贴与说明一般是每天都有的，保留原样继续用。
        deductInput.value = ''
        deductOpen.value = false
      } else {
        toast(pendingSaved > 0 ? `已提交${ok > 1 ? ` ${ok} 笔` : ''}，等班组长审核` : (ok > 1 ? `已连记 ${ok} 天` : '记工成功'))
        editorOpen.value = false
      }
    } else {
      editorOpen.value = false
    }
    await loadDay()
    await loadDayCounts()
  } catch (e: any) {
    const msg = e.response?.data?.message || '保存失败'
    toast(savedDates.length ? `${msg}；已成功保存：${savedDates.join('、')}` : msg, 'error')
  } finally {
    saving.value = false
  }
}

async function removeRecord() {
  const id = deleteTargetId.value
  if (!id) return
  try {
    await deleteRecord(id)
    toast('已删除')
    editorOpen.value = false
    await loadDay()
    await loadDayCounts()
  } catch (e: any) {
    toast(e.response?.data?.message || '删除失败', 'error')
  } finally {
    deleteTargetId.value = null
  }
}

function askDeleteRecord(id: number) {
  deleteTargetId.value = id
  deleteConfirmOpen.value = true
}

onMounted(async () => {
  // 先取工地与计件项目：工地列表用于校验「上次工地」并决定初始上下文
  try {
    const [p, pi, sr, wr] = await Promise.allSettled([listProjects({ status: 'active' }), listPieceItems({ status: 'active' }), listShiftRules(), listRules({ rule_type: 'shift_conversion', enabled: true })])
    if (p.status === 'fulfilled' && p.value.data?.code === 0) projects.value = p.value.data.data
    if (pi.status === 'fulfilled' && pi.value.data?.code === 0) pieceItems.value = pi.value.data.data
    // 班次规则只留启用的：停用班次不该出现在记工弹窗里
    if (sr.status === 'fulfilled' && sr.value.data?.code === 0) shiftRules.value = (sr.value.data.data?.rules || []).filter((r: ShiftRule) => r.enabled)
    if (wr.status === 'fulfilled' && wr.value.data?.code === 0) workRules.value = wr.value.data.data?.rules || []
  } catch {}

  // 初始化工地上下文：route.query.project → 上次工地（须仍在工地列表里）→ 全部工地
  const fromQuery = parseProjectFilter(route.query.project)
  let initial: ProjectFilter = fromQuery
  if (initial === '') {
    const stored = readLastProjectFilter()
    const ids = projects.value.map(p => p.id).filter((id): id is number => typeof id === 'number')
    initial = isProjectFilterAvailable(stored, ids) ? stored : ''
  }
  if (initial === projectFilter.value) {
    await loadDay()
  } else {
    // 赋值会触发 watch → loadDay，并写回 localStorage
    projectFilter.value = initial
  }

  await nextTick()
  dateStrip.value?.querySelector('.date-chip-active')?.scrollIntoView({ inline: 'center', block: 'nearest' })
})
</script>

<style scoped>
.date-chip {
  @apply relative flex flex-col items-center justify-center w-[40px] sm:w-11 py-1.5 rounded-md sm:rounded-lg border border-border text-foreground hover:bg-muted transition-all;
}
/* 当天已有记工：浅品牌底色 + 人数徽标（徽标颜色在模板里按是否选中区分）。 */
.date-chip-recorded {
  @apply bg-brand-500/10 border-brand-500/40 dark:bg-brand-500/20 dark:border-brand-400/50;
}
.date-chip-recorded:hover {
  @apply bg-brand-500/15 dark:bg-brand-500/25;
}
.date-chip-active {
  @apply bg-brand-gradient text-white border-transparent shadow-glow;
}
.no-scrollbar::-webkit-scrollbar {
  display: none;
}
</style>
