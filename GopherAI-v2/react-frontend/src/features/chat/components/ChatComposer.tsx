import { AppIcon } from '../../../shared/ui/AppIcon'
import { Sender } from '@ant-design/x'
import { Button, Input, type GetProps } from 'antd'
import type { ReactNode } from 'react'
import { ChatImagePreview } from '../../images/ChatImage'

function ChatInput(props: GetProps<typeof Input.TextArea>) {
  return <Input.TextArea {...props} aria-label="消息" />
}

interface Props {
  question: string
  image?: File
  busy: boolean
  sendingElsewhere: boolean
  canStop: boolean
  stopping: boolean
  notice: ReactNode
  toolbar: ReactNode
  onQuestionChange: (question: string) => void
  onImageChange: (image?: File) => void
  onSubmit: (question: string) => void
  onStop: () => void
}

export function ChatComposer({
  question, image, busy, sendingElsewhere, canStop, stopping, toolbar, notice, onQuestionChange, onImageChange, onSubmit, onStop,
}: Props) {
  return (
    <div className="chat-composer">
      {notice}
      {sendingElsewhere && (
        <p className="chat-progress" role="status">另一会话正在生成回复…</p>
      )}
      {image && (
        <ChatImagePreview file={image} disabled={busy} onChange={onImageChange} />
      )}
      <div className="composer-box">
        <Sender
          value={question}
          autoSize={{ minRows: 1, maxRows: 6 }}
          onChange={onQuestionChange}
          onKeyDown={(event) => {
            if (event.key !== 'Enter' || event.shiftKey || event.metaKey || event.ctrlKey || event.altKey) return
            if (event.nativeEvent.isComposing || event.keyCode === 229) return false
            // 自定义操作栏与键盘共用提交入口，避免依赖内置发送按钮的禁用状态。
            event.preventDefault()
            if (!event.repeat && !busy) onSubmit(question)
            return false
          }}
          submitType="enter"
          disabled={busy}
          placeholder="输入消息，按 Enter 发送"
          components={{ input: ChatInput }}
          suffix={false}
        />
        <div className="composer-actions">
          {toolbar}
          <Button htmlType="button" className={canStop ? 'chat-stop' : 'chat-send'}
            aria-label={canStop ? '停止生成' : '发送消息'}
            disabled={canStop ? stopping : busy || !question.trim()}
            onClick={event => {
              if (!canStop) onSubmit(question)
              // 原位换成停止按钮后，双击发送的第二击不得误停请求。
              else if (event.detail < 2) onStop()
            }}>
            <AppIcon name={canStop ? 'stop' : 'send'} />
            <span>{canStop ? (stopping ? '停止中' : '停止') : '发送'}</span>
          </Button>
        </div>
      </div>
    </div>
  )
}
