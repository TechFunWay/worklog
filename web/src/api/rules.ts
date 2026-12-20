import request from "./request"

export type RuleType = "shift_conversion" | "photo_attendance"
export type RuleScopeType = "global" | "team" | "project" | "worker"
export type RoundingMode = "ceil" | "floor" | "round" | "half"

export interface ShiftConversionParams {
  hours_per_day: number
  overtime_hours_per_day?: number | null
  rounding_mode: RoundingMode
  overtime_after_hours?: number | null
  overtime_multiplier?: number | null
  start_time?: string | null
  end_time?: string | null
}

export interface PhotoAttendanceSlot {
  id?: string
  name: string
  start_time: string
  end_time: string
}

export interface PhotoAttendanceParams {
  slots: PhotoAttendanceSlot[]
  high_confidence_distance: number
  review_distance: number
  require_manual_review: boolean
  allow_manual_fallback: boolean
}

export type BusinessRuleParams = ShiftConversionParams | PhotoAttendanceParams

export interface BusinessRule {
  id: number
  rule_type: RuleType
  name: string
  scope_type: RuleScopeType
  scope_id: number | null
  team_id: number | null
  params: BusinessRuleParams
  priority: number
  effective_from: string
  effective_to: string
  enabled: boolean
  version: number
  source_shift_rule_id: number | null
  created_at: string
  updated_at: string
}

export interface BusinessRuleInput {
  rule_type: RuleType
  name: string
  scope_type: RuleScopeType
  scope_id?: number | null
  team_id?: number | null
  params: BusinessRuleParams
  priority: number
  effective_from: string
  effective_to: string
  enabled: boolean
  expected_version?: number
}

export interface RuleAudit {
  id: number
  rule_id: number
  user_id: number
  action: string
  before_json: unknown
  after_json: unknown
  created_at: string
}

export interface RuleListParams {
  rule_type?: RuleType
  scope_type?: RuleScopeType
  enabled?: boolean
  project_id?: number
  worker_id?: number
  date?: string
}

export interface ResolveRuleParams {
  rule_type: RuleType
  date: string
  project_id?: number
  worker_id?: number
}

export interface ApiResponse<T> {
  code: number
  message?: string
  data: T
}

export const listRules = (params?: RuleListParams) =>
  request.get<ApiResponse<{ rules: BusinessRule[] }>>("/api/worklog/rules", { params })

export const createRule = (data: BusinessRuleInput) =>
  request.post<ApiResponse<{ rule: BusinessRule }>>("/api/worklog/rules", data)

export const updateRule = (id: number, data: BusinessRuleInput) =>
  request.put<ApiResponse<{ rule: BusinessRule }>>(`/api/worklog/rules/${id}`, data)

export const deleteRule = (id: number) =>
  request.delete<ApiResponse<{ ok: boolean }>>(`/api/worklog/rules/${id}`)

export const getRuleAudits = (id: number) =>
  request.get<ApiResponse<{ audits: RuleAudit[] }>>(`/api/worklog/rules/${id}/audits`)

export const resolveRule = (params: ResolveRuleParams) =>
  request.get<ApiResponse<{ rule: BusinessRule | null }>>("/api/worklog/rules/resolve", { params })
