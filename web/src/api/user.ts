import request from './request'

export function getUsers(page: number, pageSize: number, search?: string) {
  return request.get('/api/users', { params: { page, pageSize, search } })
}

// 全局统计（不受搜索与分页影响），用户管理页顶部四张卡片用它。
export function getUserStats() {
  return request.get('/api/users/stats')
}

// 超级管理员在后台直接添加管理员（role 省略时后端按 admin 创建）。
export function createUser(data: { username: string; password: string; role?: 'admin' | 'user' }) {
  return request.post('/api/users', data)
}

export function updateUser(id: number, data: Record<string, any>) {
  return request.put(`/api/users/${id}`, data)
}

export function deleteUser(id: number) {
  return request.delete(`/api/users/${id}`)
}

export function toggleUserStatus(id: number) {
  return request.put(`/api/users/${id}/status`)
}

export function resetUserPassword(id: number, newPassword: string) {
  return request.put(`/api/users/${id}/password`, { new_password: newPassword })
}
