import { api, checkResult, type ApiResult } from '../../../shared/api/client'

export interface DocumentIndex {
  status: 'pending' | 'processing' | 'ready' | 'failed' | 'lexical' | 'paused'
  indexedSections: number
  totalSections: number
  canRetry: boolean
}

export interface LibraryDocument {
  index?: DocumentIndex
  id: string
  fileName: string
  sizeBytes: number
  uploadedAt: string
}

export type DocumentScopeRequest =
  | { mode: 'all' }
  | { mode: 'selected'; documentIds: string[] }

export interface DocumentScope {
  scopeVersion?: string
  mode: 'all' | 'selected'
  documents: { id: string; fileName: string; available: boolean }[]
}

const documentsPath = '/file/documents'

export async function listDocuments(signal: AbortSignal) {
  const { data } = await api.get<ApiResult & { documents: LibraryDocument[] }>(documentsPath, { signal })
  checkResult(data, '无法加载资料库')
  return data.documents
}

export async function uploadDocument(file: File, signal: AbortSignal) {
  const form = new FormData()
  form.append('file', file)
  const { data } = await api.post<ApiResult & { document: LibraryDocument }>(documentsPath, form, { signal })
  checkResult(data, '上传失败')
  return data.document
}

export async function readDocument(id: string, signal: AbortSignal) {
  const { data } = await api.get<ApiResult & { document: LibraryDocument; content: string }>(
    documentsPath + '/' + encodeURIComponent(id), { signal },
  )
  checkResult(data, '无法打开资料')
  return data
}

export async function deleteDocument(id: string, signal: AbortSignal) {
  const { data } = await api.delete<ApiResult>(documentsPath + '/' + encodeURIComponent(id), { signal })
  checkResult(data, '删除失败')
}

function scopePath(sessionId: string) {
  return '/AI/chat/sessions/' + encodeURIComponent(sessionId) + '/document-scope'
}

export async function getDocumentScope(sessionId: string, signal: AbortSignal) {
  const { data } = await api.get<DocumentScope>(scopePath(sessionId), { signal })
  if (typeof data.scopeVersion !== 'string' || !/^\d+$/.test(data.scopeVersion)) throw Error('请刷新资料范围')
  return data
}

export async function saveDocumentScope(sessionId: string, scope: DocumentScopeRequest, version: string | undefined, signal: AbortSignal) {
  if (!version) throw Error('请重新加载资料')
  const { data } = await api.put<DocumentScope>(scopePath(sessionId), { ...scope, expectedScopeVersion: version }, { signal })
  if (!data.scopeVersion) throw Error('请重新加载资料')
  return data
}


export async function reindexDocument(id: string, signal: AbortSignal) {
  const { data } = await api.post<ApiResult>(documentsPath + '/' + encodeURIComponent(id) + '/reindex', null, { signal })
  checkResult(data, '无法重新建立索引')
}
