// 通用列表的列定义类型：组件与各页面共用，避免每个页面各写一份结构。
export interface ListColumn {
  key: string
  label?: string
  role?: 'title' | 'status' | 'actions'
  width?: string
  align?: 'left' | 'center' | 'right'
  class?: string
  metric?: boolean
  mobile?: 'hide'
}
