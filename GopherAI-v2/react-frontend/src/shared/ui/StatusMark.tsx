export function StatusMark({ state }: { state: string }) {
  return <span aria-hidden="true" className="status-mark" data-state={state} />
}
