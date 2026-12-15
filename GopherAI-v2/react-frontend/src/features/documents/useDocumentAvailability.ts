import { useCallback, useEffect, useRef, useState } from 'react'
import { listDocuments } from './api/documents'

export function useDocumentAvailability() {
  const [documents, setDocuments] = useState<Set<string> | null>(null)
  // 来源卡判断「文件已删除」用：拉一次资料列表，比对 citation.documentId。
  // 拉不到就保持未知，不把来源误标成已删除。
  const documentRequest = useRef<AbortController | null>(null)
  const refreshDocuments = useCallback(() => {
    documentRequest.current?.abort()
    const controller = new AbortController()
    documentRequest.current = controller
    void listDocuments(controller.signal).then((items) => {
      if (!controller.signal.aborted) setDocuments(new Set(items.map(({ id }) => id)))
    }).catch(() => {
      // 拉不到资料列表时保持「未知」。
    })
  }, [])

  useEffect(() => {
    refreshDocuments()
    return () => documentRequest.current?.abort()
  }, [refreshDocuments])

  function updateDocuments(ids: string[]) {
    setDocuments(new Set(ids))
  }

  return { documents, updateDocuments }
}
