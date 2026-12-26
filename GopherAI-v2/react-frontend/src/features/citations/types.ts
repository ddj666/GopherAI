export interface DocumentCitation {
  id: string
  documentId?: string
  sectionId?: number | string
  fileName: string
  heading?: string
  startLine: number
  endLine: number
  excerpt: string
}
