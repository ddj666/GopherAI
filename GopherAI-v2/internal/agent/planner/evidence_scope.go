package planner

import (
	"GopherAI/internal/domain/chat"

	"errors"

	"strconv"
	"strings"
)

var ambiguous = errors.New("资料字段归属不明确。同类字段必须分别写 主体|字段 或 #序号|字段，序号从1开始且不得超过资料范围。")

type Requirement struct {
	Subject, Field string
	Ordinal        int
}

func ParseFactRequirement(s string) (Requirement, error) {
	subject, field, scoped := strings.Cut(s, "|")
	if !scoped {
		subject, field = "", s
	}
	r := Requirement{Subject: strings.TrimSpace(subject), Field: strings.TrimSpace(field)}
	if r.Field == "" || strings.Contains(field, "|") || scoped && r.Subject == "" {
		return r, ambiguous
	}
	if strings.HasPrefix(r.Subject, "#") {
		n, err := strconv.Atoi(r.Subject[1:])
		if err != nil || n < 1 || strconv.Itoa(n) != r.Subject[1:] {
			return r, ambiguous
		}
		r.Ordinal = n
	}
	return r, nil
}
func ValidateFactScopes(tasks []chat.Task, size int) error {
	seen := map[string]map[string]bool{}
	for _, t := range tasks {
		for _, s := range t.RequiredFacts {
			r, err := ParseFactRequirement(s)
			if err != nil || r.Ordinal > size {
				return ambiguous
			}
			subjects := seen[r.Field]
			if subjects == nil {
				subjects = map[string]bool{}
				seen[r.Field] = subjects
			}
			if subjects[r.Subject] || subjects[""] || len(subjects) > 0 && r.Subject == "" {
				return ambiguous
			}
			subjects[r.Subject] = true
		}
	}
	return nil
}
