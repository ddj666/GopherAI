import { api, type ApiResult } from '../../../shared/api/client'

export async function login(username: string, password: string) {
  const { data } = await api.post<ApiResult & { token?: string }>('/user/login', {
    username,
    password,
  })
  if (data.status_code !== 1000 || !data.token) {
    throw new Error(data.status_msg || '登录失败，请重试')
  }
  return data.token
}
