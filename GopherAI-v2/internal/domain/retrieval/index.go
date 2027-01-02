package retrieval

// Generation belongs to one document, not to the entire query.
type Revision struct {
	DocumentID uint
	Generation int64
}

type Section struct {
	ID          uint
	Position    int
	ContentHash string
}

type Point struct {
	Section
	Vector []float32
}
