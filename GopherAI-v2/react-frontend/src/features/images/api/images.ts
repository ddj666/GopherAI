import { api, checkResult, type ApiResult } from '../../../shared/api/client'

export interface ImageDimensions {
  imageWidth?: number
  imageHeight?: number
}

interface UploadedChatImage extends ImageDimensions {
  imageId: string
}

export async function uploadChatImage(image: File, signal: AbortSignal) {
  const form = new FormData()
  form.append('image', image)
  const { data } = await api.post<ApiResult & Partial<UploadedChatImage>>('/AI/chat/images', form, { signal })
  checkResult(data, '图片上传失败，请重试')
  if (!data.imageId) throw new Error('没有收到图片编号，请重试')
  return { imageId: data.imageId, imageWidth: data.imageWidth, imageHeight: data.imageHeight }
}

export async function getChatImage(imageId: string, signal: AbortSignal) {
  const { data } = await api.get<Blob>('/AI/chat/images/' + encodeURIComponent(imageId), {
    responseType: 'blob', signal,
  })
  if (!data.type.startsWith('image/')) throw new Error('图片加载失败')
  return data
}
