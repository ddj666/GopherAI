package history

type RefKind string

const (
	Legacy  RefKind = "legacy"
	Exact   RefKind = "id"
	Ordinal RefKind = "ordinal"
)

// TurnRef keeps a session-relative position distinct from a sparse message ID.
type TurnRef struct {
	Kind   RefKind
	Value  uint
	Offset int
}

type Expanded struct {
	ID      uint
	Text    string
	ImageID string
}
