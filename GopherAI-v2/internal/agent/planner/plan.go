package planner

import (
	"GopherAI/internal/domain/chat"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

var invalid = errors.New("计划无效，请保留原目标、使用本轮可用工具并检查任务编号和依赖。")
var idPattern = regexp.MustCompile("^[A-Za-z][a-zA-Z0-9_-]{0,23}$")

func Parse(raw string, allowed map[string]bool, previous *chat.Plan, maximum int, documentCount int) (*chat.Plan, error) {
	var draft struct {
		Goal  string
		Tasks []struct {
			ID, Name, Tool           string
			RequiredFacts, DependsOn []string
			InputFrom                map[string]string
		}
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) > 16384 || !json.Valid([]byte(raw)) || dec.Decode(&draft) != nil || len(draft.Tasks) < 2 || len(draft.Tasks) > maximum || len(draft.Goal) > 600 || strings.TrimSpace(draft.Goal) == "" {
		return nil, invalid
	}
	p := &chat.Plan{Goal: draft.Goal, Status: "running", SchemaVersion: 1, PlanVersion: 1}
	byID := map[string]int{}
	for _, t := range draft.Tasks {
		if !idPattern.MatchString(t.ID) || !allowed[t.Tool] || strings.TrimSpace(t.Name) == "" || len(t.Name) > 240 || len(t.RequiredFacts) == 0 || len(t.RequiredFacts) > 10 {
			return nil, invalid
		}
		facts := map[string]bool{}
		for _, f := range t.RequiredFacts {
			if facts[f] {
				return nil, invalid
			}
			facts[f] = true
			if strings.TrimSpace(f) == "" || len(f) > 100 {
				return nil, invalid
			}
		}
		if _, dup := byID[t.ID]; dup {
			return nil, invalid
		}
		for k, v := range t.InputFrom {
			id, field, ok := strings.Cut(v, ".")
			if !ok || !slices.Contains(t.DependsOn, id) || k != field || !(k == "city" && t.Tool == "get_weather" || k == "imageId" && t.Tool == "describe_image" || k == "turnId" && t.Tool == "expand_turn") {
				return nil, invalid
			}
		}
		byID[t.ID] = len(p.Tasks)
		p.Tasks = append(p.Tasks, chat.Task{ID: t.ID, Name: t.Name, Tool: t.Tool, RequiredFacts: t.RequiredFacts, DependsOn: t.DependsOn, InputFrom: t.InputFrom, Status: "pending"})
	}
	for _, t := range p.Tasks {
		for key, from := range t.InputFrom {
			dep, ok := byID[strings.Split(from, ".")[0]]
			if !ok || key == "turnId" && p.Tasks[dep].Tool != "search_history" {
				return nil, invalid
			}
		}
	}
	if err := ValidateFactScopes(p.Tasks, documentCount); err != nil {
		return nil, err
	}
	visited := map[string]int{}
	var visit func(string) bool
	visit = func(id string) bool {
		i, ok := byID[id]
		if !ok || visited[id] == 1 {
			return false
		}
		if visited[id] == 2 {
			return true
		}
		visited[id] = 1
		for _, dep := range p.Tasks[i].DependsOn {
			if !visit(dep) {
				return false
			}
		}
		visited[id] = 2
		return true
	}
	for id := range byID {
		if !visit(id) {
			return nil, invalid
		}
	}
	if previous != nil {
		p.Goal = previous.Goal
		p.PlanVersion = previous.PlanVersion + 1
		p.Sequence = previous.Sequence
		for _, old := range previous.Tasks {
			i, ok := byID[old.ID]
			if !ok {
				return nil, invalid
			}
			t := &p.Tasks[i]
			if old.Name != t.Name || old.Tool != t.Tool || !slices.Equal(old.RequiredFacts, t.RequiredFacts) {
				return nil, invalid
			}
			t.Attempts = old.Attempts
			t.Duration = old.Duration
		}
	}
	return p, nil
}
