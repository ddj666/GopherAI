package planner

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"

	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
)

type invalidPlan struct{ code, hint string }

func (e invalidPlan) Error() string { return "计划无效。" + e.hint }

// RejectionCode never exposes model arguments, document text or user input.
func RejectionCode(err error) string {
	var e invalidPlan
	if errors.As(err, &e) {
		return e.code
	}
	return "PLAN07"
}

var invalid = invalidPlan{"PLAN03", "请保留原目标，检查每项的 id、name、tool 和非空 requiredFacts 字符串数组。"}
var invalidDependency = invalidPlan{"PLAN05", "请使用存在的任务编号，dependsOn 不得循环或省略 inputFrom 引用的任务。"}
var idPattern = regexp.MustCompile("^[A-Za-z][a-zA-Z0-9_-]{0,23}$")

func Parse(raw string, allowed map[string]bool, previous *chat.Plan, maximum int, documentCount int, catalogs ...tool.Registry) (*chat.Plan, error) {
	var draft struct {
		Goal  string
		Tasks []struct {
			ID, Name, Tool           string
			RequiredFacts, DependsOn []string
			InputFrom                map[string]string
			Outputs                  map[string]chat.OutputSpec
		}
	}
	if len(raw) > 16384 || !tool.DecodeStrictJSON(raw, &draft) {
		return nil, invalidPlan{"PLAN01", "仅提交符合工具定义的 JSON 对象，所有任务放在 tasks 数组中。"}
	}
	if len(draft.Tasks) > maximum {
		return nil, invalidPlan{"PLAN08", "任务数量超出上限，请合并同类查询。"}
	}
	if len(draft.Tasks) < 2 || len(draft.Goal) > 600 || strings.TrimSpace(draft.Goal) == "" {
		return nil, invalid
	}
	p := &chat.Plan{Goal: draft.Goal, Status: "running", SchemaVersion: 1, PlanVersion: 1}
	byID := map[string]int{}
	for _, t := range draft.Tasks {
		if t.Tool != "" && !allowed[t.Tool] {
			return nil, invalidPlan{"PLAN04", "每项 tool 只能选用本轮提供的业务工具。"}
		}
		if !idPattern.MatchString(t.ID) || t.Tool == "" || strings.TrimSpace(t.Name) == "" || len(t.Name) > 240 || len(t.RequiredFacts) == 0 || len(t.RequiredFacts) > 10 {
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
			return nil, invalidPlan{"PLAN02", "每项使用唯一任务编号。"}
		}
		for k, v := range t.InputFrom {
			id, field, ok := strings.Cut(v, ".")
			if !ok || !slices.Contains(t.DependsOn, id) || !idPattern.MatchString(k) || !idPattern.MatchString(field) {
				return nil, invalidPlan{"PLAN06", "参数来源必须引用前置任务的有效输出。"}
			}
		}
		byID[t.ID] = len(p.Tasks)
		p.Tasks = append(p.Tasks, chat.Task{ID: t.ID, Outputs: t.Outputs, Name: t.Name, Tool: t.Tool, RequiredFacts: t.RequiredFacts, DependsOn: t.DependsOn, InputFrom: t.InputFrom, Status: "pending"})
	}
	if len(catalogs) > 0 {
		if err := validateContracts(p, catalogs[0], byID, documentCount); err != nil {
			return nil, err
		}
	} else if err := ValidateFactScopes(p.Tasks, documentCount); err != nil {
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
			return nil, invalidDependency
		}
	}
	if previous != nil {
		p.Goal = previous.Goal
		p.PlanVersion = previous.PlanVersion + 1
		p.Sequence = previous.Sequence
		for _, old := range previous.Tasks {
			i, ok := byID[old.ID]
			if !ok {
				return nil, invalidDependency
			}
			t := &p.Tasks[i]
			if !maps.Equal(t.Outputs, old.Outputs) || old.Name != t.Name || old.Tool != t.Tool || !slices.Equal(old.RequiredFacts, t.RequiredFacts) {
				return nil, invalid
			}
			t.Attempts = old.Attempts
			t.Duration = old.Duration
		}
	}
	return p, nil
}

// Dynamic outputs may expose requested fields, never arbitrary resource IDs.
func validateContracts(p *chat.Plan, reg tool.Registry, byID map[string]int, documents int) error {
	var docs []chat.Task
	for _, t := range p.Tasks {
		entry, ok := reg.Lookup(t.Tool)
		if !ok || entry.Unavailable != "" || len(t.Outputs) > 10 {
			return invalid
		}
		if entry.Contract.Category == tool.Documents {
			docs = append(docs, t)
		}
		for alias, out := range t.Outputs {
			if !idPattern.MatchString(alias) || entry.Contract.Category != tool.Documents || !slices.Contains(t.RequiredFacts, out.Field) || !slices.Contains([]string{"text", "number", "date", "bool"}, out.Kind) {
				return invalidDependency
			}
		}
		for key, from := range t.InputFrom {
			id, field, _ := strings.Cut(from, ".")
			index, exists := byID[id]
			if !exists {
				return invalidDependency
			}
			dep := p.Tasks[index]
			prev, _ := reg.Lookup(dep.Tool)
			kind := prev.Contract.Outputs[field]
			if spec, ok := dep.Outputs[field]; ok {
				kind = spec.Kind
			}
			if kind == "" || entry.Contract.Inputs[key] != kind {
				return invalidDependency
			}
		}
	}
	return ValidateFactScopes(docs, documents)
}
