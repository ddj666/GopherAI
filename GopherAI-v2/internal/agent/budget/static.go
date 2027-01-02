package budget

import (
	"GopherAI/internal/agent/history"
	"encoding/json"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"reflect"
	"slices"
	"sync"
)

type definitionCost struct {
	description string
	params      *jsonschema.Schema
	tokens      int
}

// Only application-owned, constant ParameterInfo declarations opt in at
// initialization. Never insert schemas observed in a user request.
var staticCosts sync.Map

func StaticTool(name, desc string, fields map[string]*schema.ParameterInfo) func() *schema.ToolInfo {
	template := schema.NewParamsOneOfByParams(fields)
	params, err := template.ToJSONSchema()
	if err == nil {
		raw, e := json.Marshal([]any{name, desc, params})
		if e == nil {
			staticCosts.LoadOrStore(name, definitionCost{desc, params, history.EstimateTokens(string(raw))})
		}
	}
	// ParameterInfo is private in ParamsOneOf. ToJSONSchema constructs a fresh
	// mutable tree on each call. Neither that tree nor the wrapper is shared.
	return func() *schema.ToolInfo {
		p := *template
		return &schema.ToolInfo{Name: name, Desc: desc, ParamsOneOf: &p}
	}
}

// JSON object order does not affect EstimateTokens. Extra schema constraints,
// modified enum values or per-task properties must use the full encoder.
func sameParameters(actual, want *jsonschema.Schema) bool {
	if actual == nil || want == nil {
		return actual == want
	}
	if actual.Type != want.Type || actual.Description != want.Description || !sameRequired(actual.Required, want.Required) || len(actual.Enum) != len(want.Enum) {
		return false
	}
	for i, v := range actual.Enum {
		if s, ok := v.(string); !ok || s != want.Enum[i] {
			return false
		}
	}
	rest := *actual
	rest.Type, rest.Description = "", ""
	rest.Enum, rest.Required, rest.Items, rest.Properties = nil, nil, nil, nil
	if !reflect.ValueOf(&rest).Elem().IsZero() || !sameParameters(actual.Items, want.Items) {
		return false
	}
	if actual.Properties == nil || want.Properties == nil {
		return actual.Properties == want.Properties
	}
	if actual.Properties.Len() != want.Properties.Len() {
		return false
	}
	for p := want.Properties.Oldest(); p != nil; p = p.Next() {
		value, found := actual.Properties.Get(p.Key)
		if !found || !sameParameters(value, p.Value) {
			return false
		}
	}
	return true
}

func sameRequired(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	if slices.Equal(a, b) {
		return true
	}
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}
