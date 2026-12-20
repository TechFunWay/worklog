<template>
  <div class="page-container animate-fade-in">
    <PageHeader title="规则中心" description="统一维护工时折算与照片打卡规则，按优先级和作用域生效。">
      <template #actions>
        <button type="button" class="btn-brand" @click="openEditor()">新建规则</button>
      </template>
    </PageHeader>

    <section class="surface rounded-xl p-2.5 sm:rounded-2xl sm:p-4" aria-label="规则筛选">
      <div class="grid grid-cols-1 gap-2 sm:grid-cols-3 sm:gap-3">
        <div class="min-w-0">
          <span class="mb-1 block text-[11px] font-medium text-muted-foreground">规则类型</span>
          <SelectMenu v-model="filterRuleType" :options="ruleTypeFilterOptions" @change="loadRules" />
        </div>
        <div class="min-w-0">
          <span class="mb-1 block text-[11px] font-medium text-muted-foreground">作用域</span>
          <SelectMenu v-model="filterScopeType" :options="scopeFilterOptions" @change="loadRules" />
        </div>
        <div class="min-w-0">
          <span class="mb-1 block text-[11px] font-medium text-muted-foreground">启用状态</span>
          <SelectMenu v-model="filterEnabled" :options="enabledFilterOptions" @change="loadRules" />
        </div>
      </div>
    </section>

    <section class="surface overflow-hidden rounded-xl sm:rounded-2xl" aria-label="规则列表">
      <div class="flex items-center justify-between gap-2 border-b border-border px-2.5 py-2 sm:px-4 sm:py-3">
        <h2 class="text-sm font-bold text-foreground sm:text-base">规则列表</h2>
        <span class="text-[11px] text-muted-foreground sm:text-xs">{{ rules.length }} 条{{ loading ? " · 加载中" : "" }}</span>
      </div>

      <div v-if="loading && rules.length === 0" class="empty-state">正在加载规则…</div>
      <div v-else>
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full min-w-[880px] text-sm">
            <thead>
              <tr class="bg-muted/60 text-left text-[11px] uppercase tracking-wider text-muted-foreground">
                <th class="px-3 py-2.5 font-semibold sm:px-4">类型</th>
                <th class="px-3 py-2.5 font-semibold sm:px-4">名称</th>
                <th class="px-3 py-2.5 font-semibold sm:px-4">作用域</th>
                <th class="px-3 py-2.5 font-semibold sm:px-4">优先级</th>
                <th class="px-3 py-2.5 font-semibold sm:px-4">生效时间</th>
                <th class="px-3 py-2.5 font-semibold sm:px-4">版本</th>
                <th class="px-3 py-2.5 font-semibold sm:px-4">状态</th>
                <th class="px-3 py-2.5 text-right font-semibold sm:px-4">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border">
              <tr v-for="rule in rules" :key="rule.id" class="align-top transition-colors hover:bg-muted/40">
                <td class="px-3 py-3 sm:px-4">
                  <span class="badge" :class="ruleTypeClass(rule.rule_type)">{{ ruleTypeLabel(rule.rule_type) }}</span>
                </td>
                <td class="max-w-[240px] px-3 py-3 sm:px-4">
                  <div class="truncate font-semibold text-foreground" :title="rule.name">{{ rule.name }}</div>
                  <div class="mt-0.5 truncate text-[11px] text-muted-foreground">更新于 {{ formatTime(rule.updated_at) }}</div>
                </td>
                <td class="px-3 py-3 text-muted-foreground sm:px-4">{{ scopeLabel(rule) }}</td>
                <td class="px-3 py-3 tabular-nums text-foreground sm:px-4">{{ rule.priority }}</td>
                <td class="whitespace-nowrap px-3 py-3 text-[11px] text-muted-foreground sm:px-4 sm:text-xs">{{ formatDateRange(rule) }}</td>
                <td class="px-3 py-3 tabular-nums text-muted-foreground sm:px-4">v{{ rule.version }}</td>
                <td class="px-3 py-3 sm:px-4">
                  <span class="badge" :class="rule.enabled ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300' : 'bg-muted text-muted-foreground'">
                    {{ rule.enabled ? "已启用" : "已停用" }}
                  </span>
                </td>
                <td class="px-3 py-3 sm:px-4">
                  <div class="flex flex-wrap justify-end gap-1.5">
                    <button type="button" class="btn-ghost !px-2 !py-1 text-xs" :disabled="busyRuleId !== null" @click="openEditor(rule)">编辑</button>
                    <button type="button" class="btn-ghost !px-2 !py-1 text-xs" :disabled="busyRuleId !== null" @click="openAudit(rule)">审计</button>
                    <button type="button" class="btn-ghost !px-2 !py-1 text-xs" :disabled="busyRuleId !== null" @click="toggleEnabled(rule)">{{ rule.enabled ? "停用" : "启用" }}</button>
                    <button type="button" class="btn-ghost !px-2 !py-1 text-xs !text-red-500" :disabled="busyRuleId !== null" @click="askDelete(rule)">删除</button>
                  </div>
                </td>
              </tr>
              <tr v-if="rules.length === 0">
                <td colspan="8" class="empty-state">暂无规则，点击右上角「新建规则」开始配置。</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="space-y-1.5 p-2 md:hidden">
          <div v-if="rules.length === 0" class="empty-state">暂无规则，点击右上角「新建规则」开始配置。</div>
          <article v-for="rule in rules" :key="rule.id" class="space-y-1.5 rounded-xl border border-border bg-surface/80 px-3 py-2.5">
            <div class="flex items-start gap-2">
              <div class="min-w-0 flex-1">
                <div class="flex min-w-0 items-center gap-1.5">
                  <span class="badge shrink-0" :class="ruleTypeClass(rule.rule_type)">{{ ruleTypeLabel(rule.rule_type) }}</span>
                  <h3 class="truncate text-sm font-semibold text-foreground" :title="rule.name">{{ rule.name }}</h3>
                </div>
                <p class="mt-0.5 truncate text-[11px] text-muted-foreground">{{ scopeLabel(rule) }} · 优先级 {{ rule.priority }} · v{{ rule.version }}</p>
              </div>
              <span class="badge shrink-0" :class="rule.enabled ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300' : 'bg-muted text-muted-foreground'">
                {{ rule.enabled ? "启用" : "停用" }}
              </span>
            </div>
            <p class="truncate text-[11px] text-muted-foreground">生效 {{ formatDateRange(rule) }}</p>
            <div class="flex flex-wrap gap-1.5">
              <button type="button" class="btn-ghost !px-2 !py-1 text-xs" :disabled="busyRuleId !== null" @click="openEditor(rule)">编辑</button>
              <button type="button" class="btn-ghost !px-2 !py-1 text-xs" :disabled="busyRuleId !== null" @click="openAudit(rule)">审计</button>
              <button type="button" class="btn-ghost !px-2 !py-1 text-xs" :disabled="busyRuleId !== null" @click="toggleEnabled(rule)">{{ rule.enabled ? "停用" : "启用" }}</button>
              <button type="button" class="btn-ghost !px-2 !py-1 text-xs !text-red-500" :disabled="busyRuleId !== null" @click="askDelete(rule)">删除</button>
            </div>
          </article>
        </div>
      </div>
    </section>

    <Modal v-model="editorOpen" :title="editing ? `编辑规则 · ${editing.name}` : '新建规则'" :closable="!saving">
      <div class="space-y-2.5 sm:space-y-4">
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">规则类型</span>
            <SelectMenu v-model="form.rule_type" :options="ruleTypeFormOptions" :disabled="editing !== null" />
            <p v-if="editing" class="mt-1 text-[10px] text-muted-foreground">编辑时不能更改规则类型。</p>
          </div>
          <div class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">规则名称</span>
            <input v-model="form.name" type="text" class="input-field" placeholder="如 白班工时折算" maxlength="40" />
          </div>
        </div>

        <div class="grid grid-cols-1 gap-2" :class="needsScopeId || needsTeamId ? 'sm:grid-cols-2' : 'sm:grid-cols-1'">
          <div class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">作用域</span>
            <SelectMenu v-model="form.scope_type" :options="scopeFormOptions" @change="handleScopeChange" />
          </div>
          <div v-if="needsScopeId" class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">{{ form.scope_type === "project" ? "工地 ID" : "工人 ID" }}</span>
            <input v-model="form.scope_id" type="text" inputmode="numeric" class="input-field tabular-nums" :placeholder="form.scope_type === 'project' ? '填写工地 ID' : '填写工人 ID'" />
          </div>
          <div v-else-if="needsTeamId" class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">团队 ID</span>
            <input v-model="form.team_id" type="text" inputmode="numeric" class="input-field tabular-nums" placeholder="填写团队 ID" />
          </div>
        </div>

        <div class="grid grid-cols-2 gap-2">
          <div class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">优先级</span>
            <input v-model="form.priority" type="text" inputmode="numeric" class="input-field tabular-nums" placeholder="0" />
          </div>
          <div class="flex items-center justify-between gap-2 rounded-lg border border-border bg-muted/30 px-2.5 py-1.5">
            <div class="min-w-0">
              <div class="text-[11px] font-semibold text-foreground">启用规则</div>
              <div class="text-[10px] text-muted-foreground">停用后不参与匹配</div>
            </div>
            <button type="button" role="switch" :aria-checked="form.enabled" class="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center" @click="form.enabled = !form.enabled">
              <span class="relative block h-6 w-11 rounded-full transition-colors" :class="form.enabled ? 'bg-brand-500' : 'bg-muted-foreground/30'">
                <span class="absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all" :class="form.enabled ? 'left-[22px]' : 'left-0.5'"></span>
              </span>
            </button>
          </div>
        </div>

        <div class="grid grid-cols-2 gap-2">
          <div class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">生效开始</span>
            <input v-model="form.effective_from" type="date" class="input-field" />
          </div>
          <div class="min-w-0">
            <span class="mb-1 block text-[11px] font-medium text-muted-foreground">生效结束</span>
            <input v-model="form.effective_to" type="date" class="input-field" />
          </div>
        </div>

        <section v-if="form.rule_type === 'shift_conversion'" class="group-card">
          <div class="group-title"><span class="group-dot bg-brand-500"></span>工时折算参数</div>
          <div class="grid grid-cols-2 gap-2">
            <div class="min-w-0">
              <span class="mb-1 block text-[11px] text-muted-foreground">多少小时算一天</span>
              <input v-model="shiftParams.hours_per_day" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 8" />
            </div>
            <div class="min-w-0">
              <span class="mb-1 block text-[11px] text-muted-foreground">加班小时基数</span>
              <input v-model="shiftParams.overtime_hours_per_day" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="留空沿用正常基数" />
            </div>
            <div class="min-w-0">
              <span class="mb-1 block text-[11px] text-muted-foreground">不足取整方式</span>
              <SelectMenu v-model="shiftParams.rounding_mode" :options="roundingOptions" />
            </div>
            <div class="min-w-0">
              <span class="mb-1 block text-[11px] text-muted-foreground">超过几小时算加班</span>
              <input v-model="shiftParams.overtime_after_hours" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="留空不单列加班" />
            </div>
            <div class="min-w-0">
              <span class="mb-1 block text-[11px] text-muted-foreground">加班倍率</span>
              <input v-model="shiftParams.overtime_multiplier" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 1.5" />
            </div>
            <div class="min-w-0">
              <span class="mb-1 block text-[11px] text-muted-foreground">默认开始时间</span>
              <input v-model="shiftParams.start_time" type="time" class="input-field" />
            </div>
            <div class="min-w-0">
              <span class="mb-1 block text-[11px] text-muted-foreground">默认结束时间</span>
              <input v-model="shiftParams.end_time" type="time" class="input-field" />
            </div>
          </div>
        </section>

        <section v-else class="space-y-2">
          <div class="group-card">
            <div class="flex items-center justify-between gap-2">
              <div class="group-title"><span class="group-dot bg-brand-500"></span>打卡场次</div>
              <button type="button" class="btn-ghost !px-2 !py-1 text-xs" :disabled="photoParams.slots.length >= 10" @click="addSlot">添加场次</button>
            </div>
            <div class="space-y-2">
              <div v-for="(slot, index) in photoParams.slots" :key="index" class="space-y-2 rounded-lg border border-border bg-surface/60 p-2">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-[11px] font-semibold text-foreground">场次 {{ index + 1 }}</span>
                  <button type="button" class="inline-flex min-h-11 items-center px-1 text-[11px] font-medium text-red-500 disabled:opacity-40" :disabled="photoParams.slots.length <= 1" @click="removeSlot(index)">移除</button>
                </div>
                <input v-model="slot.name" type="text" class="input-field" placeholder="场次名称，如 上班打卡" maxlength="30" />
                <div class="grid grid-cols-2 gap-2">
                  <div class="min-w-0">
                    <span class="mb-1 block text-[11px] text-muted-foreground">开始时间</span>
                    <input v-model="slot.start_time" type="time" class="input-field" />
                  </div>
                  <div class="min-w-0">
                    <span class="mb-1 block text-[11px] text-muted-foreground">结束时间</span>
                    <input v-model="slot.end_time" type="time" class="input-field" />
                  </div>
                </div>
              </div>
            </div>
          </div>

          <div class="group-card">
            <div class="group-title"><span class="group-dot bg-brand-500"></span>识别与复核阈值</div>
            <div class="grid grid-cols-2 gap-2">
              <div class="min-w-0">
                <span class="mb-1 block text-[11px] text-muted-foreground">高置信距离阈值</span>
                <input v-model="photoParams.high_confidence_distance" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 0.5" />
              </div>
              <div class="min-w-0">
                <span class="mb-1 block text-[11px] text-muted-foreground">人工复核距离阈值</span>
                <input v-model="photoParams.review_distance" type="text" inputmode="decimal" class="input-field tabular-nums" placeholder="如 0.7" />
              </div>
            </div>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <div class="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface/60 p-2">
                <div class="min-w-0">
                  <div class="text-[11px] font-semibold text-foreground">必须人工复核</div>
                  <div class="text-[10px] text-muted-foreground">识别结果需人工确认</div>
                </div>
                <button type="button" role="switch" :aria-checked="photoParams.require_manual_review" class="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center" @click="photoParams.require_manual_review = !photoParams.require_manual_review">
                  <span class="relative block h-6 w-11 rounded-full transition-colors" :class="photoParams.require_manual_review ? 'bg-brand-500' : 'bg-muted-foreground/30'">
                    <span class="absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all" :class="photoParams.require_manual_review ? 'left-[22px]' : 'left-0.5'"></span>
                  </span>
                </button>
              </div>
              <div class="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface/60 p-2">
                <div class="min-w-0">
                  <div class="text-[11px] font-semibold text-foreground">允许人工补记</div>
                  <div class="text-[10px] text-muted-foreground">识别失败时可手动提交</div>
                </div>
                <button type="button" role="switch" :aria-checked="photoParams.allow_manual_fallback" class="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center" @click="photoParams.allow_manual_fallback = !photoParams.allow_manual_fallback">
                  <span class="relative block h-6 w-11 rounded-full transition-colors" :class="photoParams.allow_manual_fallback ? 'bg-brand-500' : 'bg-muted-foreground/30'">
                    <span class="absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all" :class="photoParams.allow_manual_fallback ? 'left-[22px]' : 'left-0.5'"></span>
                  </span>
                </button>
              </div>
            </div>
          </div>
        </section>

        <section v-if="form.rule_type === 'shift_conversion'" class="rounded-xl border border-brand-500/20 bg-brand-500/5 p-2.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div class="text-[11px] font-bold text-foreground sm:text-xs">取整预览</div>
              <div class="text-[10px] text-muted-foreground">正常与加班分别按各自基数取整</div>
            </div>
            <label class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
              <span>示例工时</span>
              <input v-model="previewHours" type="text" inputmode="decimal" class="input-field !w-24 !py-1 text-center tabular-nums" placeholder="9.5" />
            </label>
          </div>
          <div v-if="shiftPreview" class="mt-2 grid grid-cols-3 gap-1.5 text-center">
            <div class="rounded-lg bg-surface/70 px-1.5 py-1.5">
              <div class="text-[10px] text-muted-foreground">正常工时</div>
              <div class="text-xs font-bold text-foreground">{{ formatNumber(shiftPreview.normalHours) }}h</div>
              <div class="text-[11px] text-brand-700 dark:text-brand-300">→ {{ shiftPreview.normalDays }} 天</div>
            </div>
            <div class="rounded-lg bg-surface/70 px-1.5 py-1.5">
              <div class="text-[10px] text-muted-foreground">加班工时</div>
              <div class="text-xs font-bold text-foreground">{{ formatNumber(shiftPreview.overtimeHours) }}h</div>
              <div class="text-[11px] text-brand-700 dark:text-brand-300">→ {{ shiftPreview.overtimeDays }} 天</div>
            </div>
            <div class="rounded-lg bg-surface/70 px-1.5 py-1.5">
              <div class="text-[10px] text-muted-foreground">合计</div>
              <div class="text-xs font-bold text-foreground">计工天数</div>
              <div class="text-[11px] text-brand-700 dark:text-brand-300">{{ shiftPreview.totalDays }} 天</div>
            </div>
          </div>
          <p v-else class="mt-2 text-[11px] text-muted-foreground">填写有效的工时基数与示例工时后显示取整结果。</p>
          <p v-if="shiftPreview?.multiplier" class="mt-1.5 text-[10px] text-muted-foreground">加班倍率 {{ formatNumber(shiftPreview.multiplier) }}× 将在金额计算时生效。</p>
        </section>

        <section v-else class="rounded-xl border border-brand-500/20 bg-brand-500/5 p-2.5">
          <div class="text-[11px] font-bold text-foreground sm:text-xs">规则预览</div>
          <div class="mt-1.5 space-y-1">
            <div v-for="(slot, index) in photoParams.slots" :key="index" class="truncate text-[11px] text-muted-foreground">
              {{ index + 1 }}. {{ slot.name || "未命名场次" }} · {{ slot.start_time || "--:--" }}–{{ slot.end_time || "--:--" }}
            </div>
          </div>
          <p class="mt-1.5 text-[10px] leading-relaxed text-muted-foreground">
            高置信阈值 {{ photoParams.high_confidence_distance || "—" }}，复核阈值 {{ photoParams.review_distance || "—" }}；
            强制人工复核：{{ photoParams.require_manual_review ? "是" : "否" }}；允许人工补记：{{ photoParams.allow_manual_fallback ? "是" : "否" }}。
          </p>
        </section>

        <div class="flex gap-2 border-t border-border pt-2.5 sm:pt-4">
          <button type="button" class="btn-ghost flex-1" :disabled="saving" @click="editorOpen = false">取消</button>
          <button type="button" class="btn-brand flex-1" data-modal-submit :disabled="saving" @click="save">{{ saving ? "保存中…" : "保存" }}</button>
        </div>
      </div>
    </Modal>

    <Modal v-model="auditOpen" :title="auditRule ? `规则审计 · ${auditRule.name}` : '规则审计'">
      <div v-if="auditLoading" class="empty-state">正在加载变更记录…</div>
      <div v-else-if="audits.length === 0" class="empty-state">暂无变更记录</div>
      <div v-else class="space-y-2">
        <article v-for="audit in audits" :key="audit.id" class="space-y-2 rounded-xl border border-border bg-surface/70 p-2.5">
          <div class="flex flex-wrap items-center justify-between gap-1.5">
            <span class="badge" :class="auditActionClass(audit.action)">{{ auditActionLabel(audit.action) }}</span>
            <span class="text-[10px] text-muted-foreground">{{ formatTime(audit.created_at) }}</span>
          </div>
          <div class="text-[11px] text-muted-foreground">操作人 ID：{{ audit.user_id }}</div>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div class="min-w-0">
              <div class="mb-1 text-[10px] font-semibold text-muted-foreground">变更前</div>
              <pre class="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted/60 p-2 text-[11px] leading-relaxed text-foreground/80">{{ auditJson(audit.before_json) }}</pre>
            </div>
            <div class="min-w-0">
              <div class="mb-1 text-[10px] font-semibold text-muted-foreground">变更后</div>
              <pre class="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted/60 p-2 text-[11px] leading-relaxed text-foreground/80">{{ auditJson(audit.after_json) }}</pre>
            </div>
          </div>
        </article>
      </div>
    </Modal>

    <ConfirmDialog v-model="confirmOpen" title="删除规则" :message="confirmMessage" confirm-text="删除并停用" confirm-type="danger" @confirm="confirmAction()" />
    <Toast :message="toastMsg" :type="toastType" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue"
import PageHeader from "../components/PageHeader.vue"
import Modal from "../components/Modal.vue"
import ConfirmDialog from "../components/ConfirmDialog.vue"
import Toast from "../components/Toast.vue"
import SelectMenu from "../components/SelectMenu.vue"
import {
  createRule,
  deleteRule,
  getRuleAudits,
  listRules,
  updateRule,
  type BusinessRule,
  type BusinessRuleInput,
  type BusinessRuleParams,
  type PhotoAttendanceParams,
  type RuleAudit,
  type RuleListParams,
  type RuleScopeType,
  type RuleType,
  type RoundingMode,
  type ShiftConversionParams,
} from "../api/rules"
import { roundHoursToDays } from "../utils/hour2day"

const RULE_TYPE_LABELS: Record<RuleType, string> = {
  shift_conversion: "工时折算",
  photo_attendance: "照片打卡",
}

const SCOPE_LABELS: Record<RuleScopeType, string> = {
  global: "全局",
  team: "团队",
  project: "工地",
  worker: "工人",
}

const ruleTypeFilterOptions = [
  { value: "all", label: "全部类型" },
  { value: "shift_conversion", label: "工时折算" },
  { value: "photo_attendance", label: "照片打卡" },
]

const ruleTypeFormOptions = [
  { value: "shift_conversion", label: "工时折算" },
  { value: "photo_attendance", label: "照片打卡" },
]

const scopeFilterOptions = [
  { value: "all", label: "全部作用域" },
  { value: "global", label: "全局" },
  { value: "team", label: "团队" },
  { value: "project", label: "工地" },
  { value: "worker", label: "工人" },
]

const scopeFormOptions = computed(() => [
  { value: "global", label: "全局" },
  { value: "team", label: "团队" },
  { value: "project", label: "工地" },
  ...(form.value.rule_type === "shift_conversion" ? [{ value: "worker", label: "工人" }] : []),
])

const enabledFilterOptions = [
  { value: "all", label: "全部状态" },
  { value: "true", label: "已启用" },
  { value: "false", label: "已停用" },
]

const roundingOptions = [
  { value: "ceil", label: "不足按一天" },
  { value: "floor", label: "不足不计" },
  { value: "round", label: "四舍五入" },
  { value: "half", label: "按半天计" },
]

interface RuleForm {
  rule_type: RuleType
  name: string
  scope_type: RuleScopeType
  scope_id: string
  team_id: string
  priority: string
  effective_from: string
  effective_to: string
  enabled: boolean
}

interface ShiftParamsForm {
  hours_per_day: string
  overtime_hours_per_day: string
  rounding_mode: RoundingMode
  overtime_after_hours: string
  overtime_multiplier: string
  start_time: string
  end_time: string
}

interface PhotoSlotForm {
  id: string
  name: string
  start_time: string
  end_time: string
}

interface PhotoParamsForm {
  slots: PhotoSlotForm[]
  high_confidence_distance: string
  review_distance: string
  require_manual_review: boolean
  allow_manual_fallback: boolean
}

function todayInput(): string {
  const now = new Date()
  return new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

function emptySlot(): PhotoSlotForm {
  return { id: `slot_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`, name: "", start_time: "", end_time: "" }
}

function emptyShiftParams(): ShiftParamsForm {
  return {
    hours_per_day: "8",
    overtime_hours_per_day: "",
    rounding_mode: "ceil",
    overtime_after_hours: "",
    overtime_multiplier: "",
    start_time: "",
    end_time: "",
  }
}

function emptyPhotoParams(): PhotoParamsForm {
  return {
    slots: [emptySlot()],
    high_confidence_distance: "0.5",
    review_distance: "0.7",
    require_manual_review: true,
    allow_manual_fallback: true,
  }
}

function emptyForm(): RuleForm {
  return {
    rule_type: "shift_conversion",
    name: "",
    scope_type: "global",
    scope_id: "",
    team_id: "",
    priority: "0",
    effective_from: todayInput(),
    effective_to: "",
    enabled: true,
  }
}

const rules = ref<BusinessRule[]>([])
const loading = ref(false)
const saving = ref(false)
const busyRuleId = ref<number | null>(null)
const toastMsg = ref("")
const toastType = ref<"success" | "error">("success")
let toastSequence = 0

const filterRuleType = ref<RuleType | "all">("all")
const filterScopeType = ref<RuleScopeType | "all">("all")
const filterEnabled = ref<"all" | "true" | "false">("all")

const editorOpen = ref(false)
const editing = ref<BusinessRule | null>(null)
const form = ref<RuleForm>(emptyForm())
const shiftParams = ref<ShiftParamsForm>(emptyShiftParams())
const photoParams = ref<PhotoParamsForm>(emptyPhotoParams())
const previewHours = ref("9.5")

const auditOpen = ref(false)
const auditRule = ref<BusinessRule | null>(null)
const audits = ref<RuleAudit[]>([])
const auditLoading = ref(false)
let auditSequence = 0

const confirmOpen = ref(false)
const confirmMessage = ref("")
const confirmAction = ref<() => void | Promise<void>>(() => {})

const needsScopeId = computed(() => form.value.scope_type === "project" || form.value.scope_type === "worker")
const needsTeamId = computed(() => form.value.scope_type === "team")

const listParams = computed<RuleListParams>(() => {
  const params: RuleListParams = {}
  if (filterRuleType.value !== "all") params.rule_type = filterRuleType.value
  if (filterScopeType.value !== "all") params.scope_type = filterScopeType.value
  if (filterEnabled.value !== "all") params.enabled = filterEnabled.value === "true"
  return params
})

const shiftPreview = computed(() => {
  const base = Number(shiftParams.value.hours_per_day)
  const sample = Number(previewHours.value)
  if (!Number.isFinite(base) || base <= 0 || !Number.isFinite(sample) || sample < 0) return null

  const overtimeAfterRaw = shiftParams.value.overtime_after_hours.trim()
  const overtimeAfter = overtimeAfterRaw ? Number(overtimeAfterRaw) : base
  const threshold = Number.isFinite(overtimeAfter) && overtimeAfter >= 0 ? overtimeAfter : base
  const normalHours = Math.min(sample, threshold)
  const overtimeHours = Math.max(0, sample - threshold)
  const overtimeBaseRaw = shiftParams.value.overtime_hours_per_day.trim()
  const overtimeBase = overtimeBaseRaw ? Number(overtimeBaseRaw) : base
  const validOvertimeBase = Number.isFinite(overtimeBase) && overtimeBase > 0 ? overtimeBase : base
  const normalDays = roundHoursToDays(normalHours, base, shiftParams.value.rounding_mode)
  const overtimeDays = roundHoursToDays(overtimeHours, validOvertimeBase, shiftParams.value.rounding_mode)
  const multiplierRaw = shiftParams.value.overtime_multiplier.trim()
  const multiplier = multiplierRaw ? Number(multiplierRaw) : null

  return {
    normalHours,
    overtimeHours,
    normalDays,
    overtimeDays,
    totalDays: normalDays + overtimeDays,
    multiplier: multiplier !== null && Number.isFinite(multiplier) ? multiplier : null,
  }
})

function toast(message: string, type: "success" | "error" = "success") {
  const sequence = ++toastSequence
  toastType.value = type
  toastMsg.value = ""
  window.setTimeout(() => {
    if (sequence === toastSequence) toastMsg.value = message
  }, 0)
}

function errorMessage(error: unknown, fallback: string): string {
  const value = error as { response?: { data?: { message?: string } } }
  return value.response?.data?.message || fallback
}

function ruleTypeLabel(type: RuleType): string {
  return RULE_TYPE_LABELS[type]
}

function ruleTypeClass(type: RuleType): string {
  return type === "shift_conversion"
    ? "bg-brand-500/10 text-brand-700 dark:text-brand-300"
    : "bg-violet-100 text-violet-700 dark:bg-violet-500/15 dark:text-violet-300"
}

function scopeLabel(rule: BusinessRule): string {
  if (rule.scope_type === "global") return "全局"
  if (rule.scope_type === "team") return `团队 #${rule.team_id ?? rule.scope_id ?? "—"}`
  if (rule.scope_type === "project") return `工地 #${rule.scope_id ?? "—"}`
  return `工人 #${rule.scope_id ?? "—"}`
}

function formatTime(value: string): string {
  if (!value) return "—"
  return value.replace("T", " ").slice(0, 16)
}

function formatDateRange(rule: BusinessRule): string {
  const from = rule.effective_from ? rule.effective_from.slice(0, 10) : "—"
  const to = rule.effective_to ? rule.effective_to.slice(0, 10) : "长期"
  return `${from} 至 ${to}`
}

function formatNumber(value: number): string {
  if (!Number.isFinite(value)) return "—"
  return String(Number(value.toFixed(2)))
}

function stringNumber(value: unknown, fallback = ""): string {
  if (value === null || value === undefined || value === "") return fallback
  return String(value)
}

function dateInput(value: string): string {
  return value ? value.slice(0, 10) : ""
}

function boolValue(value: unknown, fallback = false): boolean {
  return typeof value === "boolean" ? value : fallback
}

function shiftParamsFrom(params: BusinessRuleParams): ShiftParamsForm {
  const value = params as Partial<ShiftConversionParams>
  return {
    hours_per_day: stringNumber(value.hours_per_day, "8"),
    overtime_hours_per_day: stringNumber(value.overtime_hours_per_day),
    rounding_mode: value.rounding_mode || "ceil",
    overtime_after_hours: stringNumber(value.overtime_after_hours),
    overtime_multiplier: stringNumber(value.overtime_multiplier),
    start_time: value.start_time || "",
    end_time: value.end_time || "",
  }
}

function photoParamsFrom(params: BusinessRuleParams): PhotoParamsForm {
  const value = params as Partial<PhotoAttendanceParams>
  const slots = Array.isArray(value.slots) && value.slots.length > 0
    ? value.slots.map((slot, index) => ({
        id: slot.id || (index === 0 ? "morning" : index === 1 ? "afternoon" : `custom_${index + 1}`),
        name: slot.name || "",
        start_time: slot.start_time || "",
        end_time: slot.end_time || "",
      }))
    : [emptySlot()]
  return {
    slots,
    high_confidence_distance: stringNumber(value.high_confidence_distance, "0.5"),
    review_distance: stringNumber(value.review_distance, "0.7"),
    require_manual_review: boolValue(value.require_manual_review),
    allow_manual_fallback: boolValue(value.allow_manual_fallback, true),
  }
}

function ruleToInput(rule: BusinessRule, enabled = rule.enabled): BusinessRuleInput {
  return {
    rule_type: rule.rule_type,
    name: rule.name,
    scope_type: rule.scope_type,
    scope_id: rule.scope_type === "project" || rule.scope_type === "worker" ? rule.scope_id : null,
    team_id: rule.scope_type === "team" ? rule.team_id : null,
    params: rule.params,
    priority: rule.priority,
    effective_from: rule.effective_from,
    effective_to: rule.effective_to,
    enabled,
    expected_version: rule.version,
  }
}

function optionalNumber(value: string): number | null {
  const raw = value.trim()
  return raw ? Number(raw) : null
}

function buildInput(): BusinessRuleInput {
  let params: BusinessRuleParams
  if (form.value.rule_type === "shift_conversion") {
    params = {
      hours_per_day: Number(shiftParams.value.hours_per_day),
      overtime_hours_per_day: optionalNumber(shiftParams.value.overtime_hours_per_day),
      rounding_mode: shiftParams.value.rounding_mode,
      overtime_after_hours: optionalNumber(shiftParams.value.overtime_after_hours),
      overtime_multiplier: optionalNumber(shiftParams.value.overtime_multiplier),
      start_time: shiftParams.value.start_time || null,
      end_time: shiftParams.value.end_time || null,
    }
  } else {
    params = {
      slots: photoParams.value.slots.map((slot) => ({
        id: slot.id,
        name: slot.name.trim(),
        start_time: slot.start_time,
        end_time: slot.end_time,
      })),
      high_confidence_distance: Number(photoParams.value.high_confidence_distance),
      review_distance: Number(photoParams.value.review_distance),
      require_manual_review: photoParams.value.require_manual_review,
      allow_manual_fallback: photoParams.value.allow_manual_fallback,
    }
  }

  return {
    rule_type: form.value.rule_type,
    name: form.value.name.trim(),
    scope_type: form.value.scope_type,
    scope_id: needsScopeId.value ? Number(form.value.scope_id) : null,
    team_id: needsTeamId.value ? Number(form.value.team_id) : null,
    params,
    priority: Number(form.value.priority),
    effective_from: form.value.effective_from,
    effective_to: form.value.effective_to,
    enabled: form.value.enabled,
    expected_version: editing.value?.version,
  }
}

function positiveInteger(raw: string): boolean {
  const value = Number(raw)
  return Number.isInteger(value) && value > 0
}

function nonNegativeNumber(raw: string): boolean {
  const value = Number(raw)
  return Number.isFinite(value) && value >= 0
}

function positiveNumber(raw: string): boolean {
  const value = Number(raw)
  return Number.isFinite(value) && value > 0
}

function validateForm(): string | null {
  if (!form.value.name.trim()) return "请填写规则名称"
  const priority = Number(form.value.priority)
  if (!Number.isInteger(priority) || priority < -1000 || priority > 1000) return "优先级应在 -1000~1000 之间"
  if (form.value.effective_to && form.value.effective_to < form.value.effective_from) return "生效结束日期不能早于开始日期"
  if (needsScopeId.value && !positiveInteger(form.value.scope_id)) return "请填写有效的作用域 ID"
  if (needsTeamId.value && !positiveInteger(form.value.team_id)) return "请填写有效的团队 ID"

  if (form.value.rule_type === "shift_conversion") {
    if (!positiveNumber(shiftParams.value.hours_per_day)) return "多少小时算一天要填写大于 0 的数字"
    if (shiftParams.value.overtime_hours_per_day.trim() && !positiveNumber(shiftParams.value.overtime_hours_per_day)) return "加班小时基数要填写大于 0 的数字"
    if (shiftParams.value.overtime_after_hours.trim() && !nonNegativeNumber(shiftParams.value.overtime_after_hours)) return "加班起始工时不能为负数"
    if (shiftParams.value.overtime_multiplier.trim() && !positiveNumber(shiftParams.value.overtime_multiplier)) return "加班倍率要填写大于 0 的数字"
    if (!!shiftParams.value.start_time !== !!shiftParams.value.end_time) return "默认开始和结束时间要一起填写"
    return null
  }

  if (photoParams.value.slots.length === 0) return "至少配置一个打卡场次"
  for (let index = 0; index < photoParams.value.slots.length; index += 1) {
    const slot = photoParams.value.slots[index]
    if (!slot.name.trim()) return `请填写第 ${index + 1} 个场次名称`
    if (!slot.start_time || !slot.end_time) return `第 ${index + 1} 个场次要填写开始和结束时间`
  }
  if (!nonNegativeNumber(photoParams.value.high_confidence_distance)) return "高置信距离阈值不能为负数"
  if (!nonNegativeNumber(photoParams.value.review_distance)) return "人工复核距离阈值不能为负数"
  if (Number(photoParams.value.high_confidence_distance) > Number(photoParams.value.review_distance)) return "高置信距离阈值不能大于人工复核距离阈值"
  return null
}

let loadSequence = 0

async function loadRules() {
  const sequence = ++loadSequence
  loading.value = true
  try {
    const response = await listRules(listParams.value)
    if (response.data.code !== 0) {
      toast(response.data.message || "加载规则失败", "error")
      return
    }
    if (sequence === loadSequence) rules.value = response.data.data?.rules || []
  } catch (error) {
    if (sequence === loadSequence) toast(errorMessage(error, "加载规则失败"), "error")
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}

function handleScopeChange() {
  form.value.scope_id = ""
  form.value.team_id = ""
}

function openEditor(rule?: BusinessRule) {
  editing.value = rule || null
  if (rule) {
    form.value = {
      rule_type: rule.rule_type,
      name: rule.name,
      scope_type: rule.scope_type,
      scope_id: stringNumber(rule.scope_id),
      team_id: stringNumber(rule.team_id),
      priority: String(rule.priority),
      effective_from: dateInput(rule.effective_from),
      effective_to: dateInput(rule.effective_to),
      enabled: rule.enabled,
    }
    shiftParams.value = shiftParamsFrom(rule.params)
    photoParams.value = photoParamsFrom(rule.params)
  } else {
    form.value = emptyForm()
    shiftParams.value = emptyShiftParams()
    photoParams.value = emptyPhotoParams()
  }
  previewHours.value = "9.5"
  editorOpen.value = true
}

async function save() {
  if (saving.value) return
  const validationMessage = validateForm()
  if (validationMessage) {
    toast(validationMessage, "error")
    return
  }

  saving.value = true
  try {
    const payload = buildInput()
    const response = editing.value
      ? await updateRule(editing.value.id, payload)
      : await createRule(payload)
    if (response.data.code !== 0) {
      toast(response.data.message || "保存规则失败", "error")
      return
    }
    editorOpen.value = false
    toast(editing.value ? "规则已更新" : "规则已创建")
    await loadRules()
  } catch (error) {
    toast(errorMessage(error, "保存规则失败"), "error")
  } finally {
    saving.value = false
  }
}

async function toggleEnabled(rule: BusinessRule) {
  if (busyRuleId.value !== null) return
  busyRuleId.value = rule.id
  try {
    const response = await updateRule(rule.id, ruleToInput(rule, !rule.enabled))
    if (response.data.code !== 0) {
      toast(response.data.message || "操作失败", "error")
      return
    }
    toast(rule.enabled ? "规则已停用" : "规则已启用")
    await loadRules()
  } catch (error) {
    toast(errorMessage(error, "操作失败"), "error")
  } finally {
    busyRuleId.value = null
  }
}

function askDelete(rule: BusinessRule) {
  confirmMessage.value = `确定删除规则「${rule.name}」？规则只会软停用，历史审计记录会保留。`
  confirmAction.value = async () => {
    if (busyRuleId.value !== null) return
    busyRuleId.value = rule.id
    try {
      const response = await deleteRule(rule.id)
      if (response.data.code !== 0) {
        toast(response.data.message || "删除失败", "error")
        return
      }
      toast("规则已停用")
      await loadRules()
    } catch (error) {
      toast(errorMessage(error, "删除失败"), "error")
    } finally {
      busyRuleId.value = null
    }
  }
  confirmOpen.value = true
}

async function openAudit(rule: BusinessRule) {
  auditRule.value = rule
  audits.value = []
  auditOpen.value = true
  auditLoading.value = true
  const sequence = ++auditSequence
  try {
    const response = await getRuleAudits(rule.id)
    if (response.data.code !== 0) {
      toast(response.data.message || "加载审计记录失败", "error")
      return
    }
    if (sequence === auditSequence) audits.value = response.data.data?.audits || []
  } catch (error) {
    if (sequence === auditSequence) toast(errorMessage(error, "加载审计记录失败"), "error")
  } finally {
    if (sequence === auditSequence) auditLoading.value = false
  }
}

function auditActionLabel(action: string): string {
  const value = action.toLowerCase()
  if (value.includes("create")) return "创建"
  if (value.includes("disable") || value.includes("stop")) return "停用"
  if (value.includes("enable") || value.includes("activate")) return "启用"
  if (value.includes("delete")) return "删除"
  if (value.includes("update") || value.includes("edit")) return "更新"
  return action || "变更"
}

function auditActionClass(action: string): string {
  const value = action.toLowerCase()
  if (value.includes("create")) return "bg-emerald-100 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300"
  if (value.includes("delete") || value.includes("disable")) return "bg-rose-100 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300"
  if (value.includes("update") || value.includes("edit")) return "bg-amber-100 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300"
  return "bg-brand-500/10 text-brand-700 dark:text-brand-300"
}

function auditJson(value: unknown): string {
  if (value === null || value === undefined || value === "") return "—"
  if (typeof value === "string") {
    try {
      return JSON.stringify(JSON.parse(value), null, 2)
    } catch {
      return value
    }
  }
  try {
    return JSON.stringify(value, null, 2) || String(value)
  } catch {
    return String(value)
  }
}

function addSlot() {
  if (photoParams.value.slots.length < 10) photoParams.value.slots.push(emptySlot())
}

function removeSlot(index: number) {
  if (photoParams.value.slots.length > 1) photoParams.value.slots.splice(index, 1)
}

onMounted(loadRules)
</script>
