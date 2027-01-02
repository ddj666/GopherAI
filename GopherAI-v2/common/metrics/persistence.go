package metrics

import "time"

// Boundaries include GORM overhead. Nil means the phase wasn't entered.
type SaveDetail struct {
	Attempt     int    `json:"attempt"`
	State       string `json:"state"`
	Begin       *int64 `json:"begin_phase_ms"`
	Session     *int64 `json:"session_ms"`
	SessionRead *int64 `json:"session_read_ms"`
	Message     *int64 `json:"message_ms"`
	Turn        *int64 `json:"turn_ms"`
	Commit      *int64 `json:"commit_phase_ms"`
	Rollback    *int64 `json:"rollback_phase_ms"`
}
type persistence struct {
	attempts            []SaveDetail
	reconcile           time.Duration
	checked, reconciled bool
}

func (m *Chat) RecordSave(row SaveDetail) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	row.Attempt = len(m.save.attempts) + 1
	m.save.attempts = append(m.save.attempts, row)
}
func (m *Chat) ReconcileSave(start time.Time, confirmed bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.save.checked = true
	m.save.reconcile += time.Since(start)
	m.save.reconciled = m.save.reconciled || confirmed
}
func (p persistence) fields(v map[string]any) {
	v["save_attempts"] = len(p.attempts)
	if len(p.attempts) > 0 {
		v["save_details"] = p.attempts
		v["save_state"] = p.attempts[len(p.attempts)-1].State
	}
	if p.checked {
		v["save_reconcile_ms"] = p.reconcile.Milliseconds()
		v["save_reconciled"] = p.reconciled
		if p.reconciled {
			v["save_state"] = "reconciled"
		}
	}
}
