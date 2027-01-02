import axios, { isAxiosError } from 'axios'
import { getToken, handleUnauthorized } from './credentials'

export interface ApiResult {
  status_code: number
  status_msg?: string
  errorCode?: string
}

/** 接口统一的业务码检查，由各功能模块共用。 */
export function checkResult(data: ApiResult, fallback: string) {
  if (data.status_code !== 1000) throw new Error(data.status_msg || fallback)
}

export const api = axios.create({ baseURL: '/api' })

api.interceptors.request.use((config) => {
  const token = getToken()
  if (token) {
    config.headers.set('Authorization', `Bearer ${token}`)
  }
  return config
})

api.interceptors.response.use(undefined, (error: unknown) => {
  if (isAxiosError(error) && error.response?.status === 401) {
    handleUnauthorized(error.config?.headers.get('Authorization'))
  }
  return Promise.reject(error)
})

export function apiIssue(error: unknown) {
  // 服务端错误可能包含数据库或上游响应，只展示已知业务提示。
  let code: unknown
  let detail: string | undefined
  if (isAxiosError<ApiResult>(error)) {
    code = error.response?.data?.errorCode
    detail = error.response?.data?.status_msg
  } else if (error instanceof Error) {
    if ('errorCode' in error) code = error.errorCode
    detail = error.message
  }
  if (code === 'result_inconsistent' || code === 'result_unconfirmed' || code === 'storage_unavailable') {
    return { kind: 'uncertain', text: '服务暂时不可用，请稍后检查发送结果。' } as const
  }
  if (code === 'execution_conflict') return { kind: 'execution', text: '其他页面已更新这条回答，正在核对最新结果。' } as const
  if (code === 'turn_conflict') return { kind: 'conflict', text: '请求与原问题不一致，请检查原记录。' } as const
  if (code === 'image_missing') return { kind: 'image', text: '找不到这张图片，请重新上传后发送。' } as const
  if (code === 'account_busy') return { kind: 'busy', text: '同时生成的会话已达上限，请稍后再试。' } as const
  if (code === 'session_busy') return { kind: 'busy', text: '本会话还有一条回复正在生成。' } as const
  if (code === 'document_scope_conflict') return { kind: 'scope', text: '资料范围已变化，请核对后重新发送。' } as const
  if (code === 'invalid_document_scope') return { kind: 'documents', text: '当前资料已不可用，请重新选择资料。' } as const
  if (code !== undefined) return
  if (detail === '找不到这张图片，请重新上传后发送。') return { kind: 'image', text: detail } as const
  if (detail === '请选择非空的 UTF-8 Markdown 或文本文件。' ||
    detail === '资料库最多保存 20 份文件，合计不能超过 10 MiB。') {
    return { kind: 'documents', text: detail } as const
  }
  if (detail === '本会话还有一条回复正在生成。') return { kind: 'busy', text: detail } as const
  if (detail === '请选择当前账号中仍可使用的资料。' || detail === '找不到该资料。') {
    return { kind: 'documents', text: '当前资料已不可用，请重新选择资料。' } as const
  }
}

export function apiErrorMessage(error: unknown, fallback: string) {
  return apiIssue(error)?.text ?? fallback
}
