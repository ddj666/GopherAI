import { Button, Input, Modal, type InputRef } from 'antd'
import { useEffect, useRef } from 'react'
import type { ChatSearchItem } from './api/search'
import { useChatSearch } from './useChatSearch'

function highlight(text: string, keyword: string) {
  if (!keyword) return text
  const needle = keyword.toLowerCase()
  const lower = text.toLowerCase()
  const parts = []
  let start = 0
  for (let index = lower.indexOf(needle); index >= 0; index = lower.indexOf(needle, start)) {
    parts.push(text.slice(start, index))
    start = index + keyword.length
    parts.push(<mark key={index}>{text.slice(index, start)}</mark>)
  }
  parts.push(text.slice(start))
  return parts
}

function SearchResultItem({ item, keyword, onChoose }: {
  item: ChatSearchItem
  keyword: string
  onChoose: (item: ChatSearchItem) => void
}) {
  return (
    <li>
      <button type="button" className="chat-search-result" onClick={() => onChoose(item)}>
        <strong>{highlight(item.sessionTitle || '未命名会话', keyword)}</strong>
        {item.messageId !== undefined && (
          <span>{item.role === 'user' ? '你' : '助手'} · {highlight(item.snippet, keyword)}</span>
        )}
      </button>
    </li>
  )
}

export function ChatSearch({ open, onClose, onChoose }: {
  open: boolean
  onClose: () => void
  onChoose: (item: ChatSearchItem) => void
}) {
  const search = useChatSearch()
  const input = useRef<InputRef>(null)
  useEffect(() => {
    if (open) input.current?.focus()
  }, [open])

  const titles = search.items.filter(({ messageId }) => messageId === undefined)
  const messages = search.items.filter(({ messageId }) => messageId !== undefined)

  return (
    <Modal className="search-dialog" open={open} onCancel={onClose} footer={null} title="搜索聊天记录" transitionName="" maskTransitionName=""
      afterOpenChange={(visible) => { if (visible) input.current?.focus() }}>
      <Input ref={input} value={search.query}
        onCompositionStart={() => search.setComposing(true)}
        onCompositionEnd={event => { search.changeQuery(event.currentTarget.value); search.setComposing(false) }} onChange={(event) => search.changeQuery(event.target.value)}
        aria-label="搜索会话标题或消息内容" placeholder="输入关键词" maxLength={100} allowClear />
      <div className="chat-search-results">
        {([[titles, '会话标题'], [messages, '聊天内容']] as const).map(([items, title]) => {
          if (!items.length) return null
          return (
            <section key={title}>
              <h3>{title}</h3>
              <ul>
                {items.map((item) => (
                  <SearchResultItem key={item.sessionId + ':' + (item.messageId ?? 'title')}
                    item={item} keyword={search.keyword} onChoose={onChoose} />
                ))}
              </ul>
            </section>
          )
        })}
        {search.loading && <p role="status">正在搜索…</p>}
        {search.error && (
          <div role="alert">
            <p>{search.error}</p>
            <Button onClick={() => { if (search.nextBefore) void search.loadMore(); else search.retrySearch() }}>重试</Button>
          </div>
        )}
        {!search.loading && !search.error && search.keyword && !search.items.length && <p>没有找到匹配的会话或消息。</p>}
        {!search.error && search.nextBefore && (
          <Button disabled={search.loading} onClick={() => void search.loadMore()}>加载更多结果</Button>
        )}
      </div>
    </Modal>
  )
}
