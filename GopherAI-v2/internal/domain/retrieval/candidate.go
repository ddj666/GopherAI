package retrieval

// Ranks start at one. A zero rank indicates that the corresponding route did
// not return this section. Scores from different routes use different scales.
type Candidate struct {
	Revision
	Section
	LexicalRank  int
	LexicalScore int
	VectorRank   int
	VectorScore  float32
	Supplemental bool
	RRFScore     float64
}

// TopK zero leaves the cross-file pool intact for lexical-only coverage.
type LexicalLimits struct {
	PerFile int
	TopK    int
}
