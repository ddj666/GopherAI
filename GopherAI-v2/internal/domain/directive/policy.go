package directive

// Policy describes a tool without capturing a user, a context or a client.
type Policy struct {
	Name  string
	Names []string
	// Hints can suggest a tool or restrict it, never require it.
	Hints        []string
	Request      func(string) bool
	NeedsContext func(string) bool
	// Validate measurements even when the tool is not available this turn.
	UnbackedReading func(basis, answer string) bool
}
