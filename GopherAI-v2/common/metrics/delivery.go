package metrics

// Delivery is server-side write telemetry. It is not a client acknowledgment.
type Delivery struct {
	State, Event, Failure string
	TerminalMS            *int64
}

func (m *Chat) SetDelivery(d Delivery) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.delivery = d
}
func (d Delivery) fields(v map[string]any) {
	if d.State == "" {
		d.State = "not_started"
	}
	v["delivery_state"] = d.State
	v["terminal_attempted"] = d.TerminalMS != nil
	v["terminal_event"] = d.Event
	v["terminal_write_ms"] = d.TerminalMS
	v["delivery_error"] = d.Failure
}
