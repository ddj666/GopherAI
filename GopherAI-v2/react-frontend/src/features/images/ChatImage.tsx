import { AppIcon } from '../../shared/ui/AppIcon'
import { Button } from 'antd'
import { useEffect, useId, useState, type RefObject } from 'react'
import { getChatImage, type ImageDimensions } from './api/images'

const imageLimit = 5 * 1024 * 1024
const imageTypes = new Set(['image/jpeg', 'image/png', 'image/webp'])
const imageAccept = '.jpg,.jpeg,.png,.webp,image/jpeg,image/png,image/webp'
const imageRule = '只能上传 JPEG、PNG 或 WebP 图片，且不超过 5 MiB'

interface ImagePickerProps {
  trigger: RefObject<HTMLInputElement | null>
  file?: File
  disabled: boolean
  onChange: (file?: File) => void
}

export function ChatImagePicker({ trigger, file, disabled, onChange }: ImagePickerProps) {
  const inputId = useId()
  const hintId = useId()
  const [error, setError] = useState('')

  return (
    <div className="chat-image-picker">
      <input
        className="chat-image-input"
        ref={trigger} id={inputId}
        name="image" aria-label={file ? '替换图片' : '上传图片'}
        type="file"
        accept={imageAccept}
        disabled={disabled}
        aria-describedby={error ? hintId : undefined}
        aria-invalid={Boolean(error)}
        onChange={(event) => {
          const chosen = event.currentTarget.files?.[0]
          event.currentTarget.value = ''
          if (!chosen) return

          const supported = chosen.type ? imageTypes.has(chosen.type) : /\.(jpe?g|png|webp)$/i.test(chosen.name)
          if (!supported || chosen.size === 0 || chosen.size > imageLimit) {
            setError(imageRule)
            return
          }

          setError('')
          onChange(chosen)
        }}
      />
      <label className="chat-image-label" htmlFor={inputId} title={file ? '替换图片' : '上传图片'}>
        <AppIcon name="image" /><span>{file ? '替换图片' : '图片'}</span>
      </label>
      {/* 格式与大小的说明只在出错时出现，平时不占工具行。 */}
      {error && <span id={hintId} className="chat-image-hint is-error" role="status">{error}</span>}
    </div>
  )
}

/** 预览放在输入框上方，显示文件名和「移除图片」。 */
export function ChatImagePreview({ file, disabled, onChange }: { file: File; disabled: boolean; onChange: (file?: File) => void }) {
  return (
    <div className="chat-image-preview">
      <ChatImage file={file} />
      <span className="chat-image-name">{file.name}</span>
      <Button
        htmlType="button"
        size="small"
        disabled={disabled}
        onClick={() => onChange()}
      >
        移除图片
      </Button>
    </div>
  )
}

type ImageSource = ({ file: File; imageId?: never } | { file?: never; imageId: string }) & ImageDimensions

export function ChatImage({ file, imageId, imageWidth, imageHeight }: ImageSource) {
  const source = file ?? imageId ?? ''
  const [view, setView] = useState<{ source: File | string; url?: string } | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    let url: string | undefined

    function show(blob: Blob) {
      if (controller.signal.aborted) return
      url = URL.createObjectURL(blob)
      setView({ source, url })
    }

    if (file) {
      show(file)
    } else if (imageId) {
      void getChatImage(imageId, controller.signal).then(show).catch(() => {
        if (!controller.signal.aborted) setView({ source })
      })
    }

    return () => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [file, imageId, source])

  const current = view?.source === source ? view : null
  const image = current?.url ? (
    <img className="chat-image" src={current.url} onError={() => setView({ source })} width={imageWidth} height={imageHeight}
      alt={file ? '待发送的图片预览' : '用户上传的图片'} />
  ) : (
    <span className={current ? 'chat-image-hint is-error' : 'chat-image-hint'} role="status">{current ? '图片加载失败' : '正在加载图片…'}</span>
  )
  if (!imageWidth || !imageHeight) return image
  const width = imageWidth / imageHeight
  return (
    <div className="chat-image-frame" style={{
      width: 'min(' + imageWidth + 'px, 22rem, calc(18rem * ' + width + '))',
      aspectRatio: imageWidth + ' / ' + imageHeight,
    }}>
      {image}
    </div>
  )
}
