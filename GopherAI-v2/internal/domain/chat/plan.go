package chat

import (
	"maps"
	"slices"
)

type Task struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Tool          string            `json:"tool"`
	RequiredFacts []string          `json:"requiredFacts"`
	DependsOn     []string          `json:"dependsOn,omitempty"`
	InputFrom     map[string]string `json:"inputFrom,omitempty"`
	Status        string            `json:"status"`
	SourceIDs     []string          `json:"sourceIds,omitempty"`
	Attempts      int               `json:"attempts,omitempty"`
	Duration      int64             `json:"durationMs,omitempty"`
}
type Plan struct {
	SchemaVersion int    `json:"schemaVersion"`
	ExecutionID   string `json:"executionId"`
	PlanVersion   int    `json:"planVersion"`
	Sequence      int    `json:"sequence"`
	Goal          string `json:"goal"`
	Tasks         []Task `json:"tasks"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
}

func (p *Plan) Copy() *Plan {
	if p == nil {
		return nil
	}
	q := *p
	q.Tasks = slices.Clone(p.Tasks)
	for i := range q.Tasks {
		task := &q.Tasks[i]
		task.SourceIDs = slices.Clone(task.SourceIDs)
		task.RequiredFacts = slices.Clone(task.RequiredFacts)
		task.DependsOn = slices.Clone(task.DependsOn)
		task.InputFrom = maps.Clone(task.InputFrom)
	}
	return &q
}
func (p *Plan) Finish(status string) {
	if p == nil {
		return
	}
	p.Sequence++
	p.Status = status
	for i, t := range p.Tasks {
		if t.Status == "completed" {
			continue
		}
		if status == "completed" {
			p.Status = "partial"
			if t.Status != "failed" {
				p.Tasks[i].Status = "blocked"
			}
		} else {
			p.Tasks[i].Status = status
		}
	}
}
