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
  toolbar: ReactNode
  onQuestionChange: (question: string) => void
  onImageChange: (image?: File) => void
  onSubmit: (question: string) => void
  onStop: () => void
}

export function ChatComposer({
  question, image, busy, sendingElsewhere, canStop, stopping, toolbar, onQuestionChange, onImageChange, onSubmit, onStop,
}: Props) {
  return (
    <div className="chat-composer">
      {toolbar}
      {sendingElsewhere && (
        <p className="chat-progress" role="status">另一会话正在生成回复…</p>
      )}
      {image && (
        <ChatImagePreview file={image} disabled={busy} onChange={onImageChange} />
      )}
      <Sender
        value={question}
        autoSize={{ minRows: 1, maxRows: 6 }}
        onChange={onQuestionChange}
        onSubmit={onSubmit}
        onKeyDown={(event) => {
          if (event.key === 'Enter' && (event.nativeEvent.isComposing || event.keyCode === 229)) return false
        }}
        submitType="enter"
        disabled={busy}
        placeholder="输入消息，按 Enter 发送"
        components={{ input: ChatInput }}
        suffix={(_, { components: { SendButton } }) => canStop
          ? <Button htmlType="button" className="chat-stop" aria-label="停止生成" disabled={stopping} onClick={onStop}>
              {stopping ? '正在停止' : '停止'}
            </Button>
          : <SendButton aria-label="发送消息" />}
      />
    </div>
  )
}
