package planner

import "GopherAI/internal/domain/chat"

type FactStatus string

const (
	Confirmed FactStatus = "confirmed"
	Missing   FactStatus = "missing"
	Withdrawn FactStatus = "withdrawn"
	Conflict  FactStatus = "conflict"
)

// A citation can support several fields. Text is the local supporting clause.
type FactEvidence struct {
	Requirement Requirement
	Status      FactStatus
	Value, Text string
	Sources     []chat.Citation
}
