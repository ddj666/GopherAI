import { useId, useState } from 'react'
import { AppIcon } from '../../../shared/ui/AppIcon'
import type { ToolStep } from '../api/chat'
import { useExecutionDetails } from '../hooks/useExecutionDetails'
import { cacheLabel, duration, priceLabel } from '../utils/executionPresentation'
import { ExecutionTimeline } from './ExecutionTimeline'
import './executionDetails.css'

type Props = { firstVisibleMs?: number; requestId: string; executionId: string; steps: ToolStep[] }

export function ExecutionDetails({ requestId, executionId, steps, firstVisibleMs }: Props) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const { details, load } = useExecutionDetails(requestId, executionId)
  const data = typeof details === 'object' ? details : undefined
  const current = data?.schemaVersion === 2
  const t = data?.timing
  return <div className="execution">
    <button className="execution-toggle" aria-controls={id} aria-expanded={open} type="button" onClick={() => {
      if (!open) void load()
      setOpen(!open)
    }}>执行详情<AppIcon name="down" size={14} /></button>
    <div id={id} hidden={!open}>
      {open && <div className="execution-panel">
        {details === 'failed' && <button type="button" onClick={() => void load()}>详情加载失败，重试</button>}
        {details === 'unavailable' && <span>本轮未记录执行详情</span>}
        {details === 'stale' && <span>回答已更新，请同步历史记录</span>}
        {details === 'loading' && <span role="status">正在读取执行详情</span>}
        {data && <>
          <dl className="execution-stats">
            {t && <div><dt>保存前耗时</dt><dd>{duration(t.elapsedMs)}</dd></div>}
            <div><dt>模型提交</dt><dd>{data.modelCalls} 次</dd></div>
            <div><dt>逻辑调用</dt><dd>{data.logicalCalls} 次</dd></div>
            <div><dt>工具执行</dt><dd>{data.toolCalls} 次</dd></div>
            <div><dt>输入 Token</dt><dd>{data.inputTokens?.toLocaleString() ?? '未记录'}</dd></div>
            <div><dt>输出 Token</dt><dd>{data.outputTokens?.toLocaleString() ?? '未记录'}</dd></div>
            <div><dt>缓存命中</dt><dd>{cacheLabel(data)}</dd></div>
            <div><dt>预计费用</dt><dd>{priceLabel(data.cost)}</dd></div>
          </dl>
          <ExecutionTimeline data={data} steps={steps} />
          {firstVisibleMs != null && <p>本页首次可见正文约 {duration(firstVisibleMs)}</p>}
          {current && <p>
            <span className="execution-stat">网关尝试 {data.gatewayAttempts} 次</span>
            <span className="execution-stat">模型重试 {data.modelRetries} 次</span>
            <span className="execution-stat">工具重试 {data.toolRetries} 次</span>
            <span className="execution-stat">工具复用 {data.reused} 次</span>
          </p>}
          {t && <p>
            <span className="execution-stat">排队 {duration(data.queueMs)}</span>
            <span className="execution-stat">等待分片 {duration(t.bufferWaitMs)}</span>
            <span className="execution-stat">本地校验 {duration(t.verificationMs)}</span>
            <span className="execution-stat">复核 {duration(t.reviewMs)}</span>
          </p>}
          {data.cost?.priceVersion && <p>模型估算 · 价格版本 {data.cost.priceVersion}</p>}
          {data.truncated && <p>仅显示汇总及部分明细</p>}
        </>}
      </div>}
    </div>
  </div>
}
