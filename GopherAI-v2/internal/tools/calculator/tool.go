// Package calculator accepts decimal operands, never executable expressions.
package calculator

import (
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"context"
	"encoding/json"
	"errors"
	"github.com/cloudwego/eino/schema"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const Name = "calculate"

var operations = []string{"add", "subtract", "multiply", "divide", "sum", "average", "difference", "percentage", "percent_change", "compare", "min", "max"}

type Operand struct {
	Value  string `json:"value"`
	Unit   string `json:"unit,omitempty"`
	Source string `json:"sourceId,omitempty"`
}
type Arguments struct {
	Operation string    `json:"operation"`
	Operands  []Operand `json:"operands"`
}

var invalid = errors.New("请核对操作、数值范围、数量、除数和单位")
var mismatchedUnits = errors.New("请核对操作数单位，不能自动折算")
var number = regexp.MustCompile(`^[+-]?\d{1,32}(\.\d{1,16})?$`)
var unitPattern = regexp.MustCompile(`^[\pL%％‰°℃℉μ²³/￥$€·]{0,16}$`)

// Calculate uses exact rationals. Only the final decimal is rounded, ties away from zero.
func Calculate(q Arguments) (string, string, error) {
	n := len(q.Operands)
	if !slices.Contains(operations, q.Operation) || n < 2 || n > 32 || n != 2 && !slices.Contains([]string{"sum", "average", "min", "max"}, q.Operation) {
		return "", "", invalid
	}
	v := make([]*big.Rat, n)
	u := q.Operands[0].Unit
	for i, o := range q.Operands {
		o.Value = evidence.SignedDecimal(o.Value)
		if !number.MatchString(o.Value) || !unitPattern.MatchString(o.Unit) {
			return "", "", invalid
		}
		if i > 0 && o.Unit != u && !(q.Operation == "multiply" && (o.Unit == "" || u == "")) && !(q.Operation == "divide" && o.Unit == "") {
			return "", "", mismatchedUnits
		}
		v[i], _ = new(big.Rat).SetString(o.Value)
	}
	x, y := v[0], v[1]
	switch q.Operation {
	case "add", "sum", "average":
		for _, b := range v[1:] {
			x.Add(x, b)
		}
		if q.Operation == "average" {
			x.Quo(x, big.NewRat(int64(n), 1))
		}
	case "subtract", "difference":
		x.Sub(x, y)
		if q.Operation == "difference" {
			x.Abs(x)
		}
		if u == "%" {
			u = "百分点"
		}
	case "multiply":
		if u != "" && q.Operands[1].Unit != "" {
			return "", "", invalid
		}
		x.Mul(x, y)
		u += q.Operands[1].Unit
	case "divide", "percentage":
		if y.Sign() == 0 {
			return "", "", invalid
		}
		x.Quo(x, y)
		if q.Operands[1].Unit != "" {
			u = ""
		}
		if q.Operation == "percentage" {
			x.Mul(x, big.NewRat(100, 1))
			u = "%"
		}
	case "percent_change":
		if x.Sign() == 0 {
			return "", "", invalid
		}
		x.Quo(new(big.Rat).Sub(y, x), new(big.Rat).Abs(x))
		x.Mul(x, big.NewRat(100, 1))
		u = "%"
	case "compare":
		return []string{"-1", "0", "1"}[x.Cmp(y)+1], "", nil
	case "min", "max":
		for _, b := range v[1:] {
			if q.Operation == "min" && x.Cmp(b) > 0 || q.Operation == "max" && x.Cmp(b) < 0 {
				x = b
			}
		}
	}
	val := strings.TrimRight(strings.TrimRight(x.FloatString(12), "0"), ".")
	if val == "-0" {
		val = "0"
	}
	return val, u, nil
}

const resultLabel = "计算结果"

var scalar = regexp.MustCompile(`(?:^|[^a-zA-Z_0-9０-９])[0-9０-９]`)

// Only decimal literals with one binary operator can be checked here.
// Neither prose nor expressions are evaluated as code.
const literal = `([+-]?[0-9]{1,32}(?:\.[0-9]{1,16})?)`

var equation = regexp.MustCompile(literal + `\s*([-+*/×÷])\s*` + literal + `\s*=\s*` + literal)
var assertion = regexp.MustCompile(`([^，。,；;！!？?\s=]{1,48})\s*为\s*` + literal + `[。.]?$`)
var emphasis = strings.NewReplacer("**", "", "__", "", "~~", "", "\u0060", "")

func normalizedMath(s string) string {
	return emphasis.Replace(strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～':
			return r - '！' + '!'
		case r == '−':
			return '-'
		case r == '　':
			return ' '
		}
		return r
	}, s))
}

func conflictingEquation(s string) bool {
	if !strings.Contains(s, "=") {
		return false
	}
	for _, pos := range equation.FindAllStringSubmatchIndex(s, -1) {
		// A suffix of a longer formula cannot be checked as a binary operation.
		left, right := strings.TrimSpace(s[:pos[0]]), strings.TrimSpace(s[pos[1]:])

		before, _ := utf8.DecodeLastRuneInString(left)
		after, _ := utf8.DecodeRuneInString(right)
		if strings.ContainsRune("0123456789.+-*/×÷", before) || strings.ContainsRune("0123456789+-*/×÷", after) {
			continue
		}
		part := func(n int) string { return s[pos[n*2]:pos[n*2+1]] }
		m := [5]string{"", part(1), part(2), part(3), part(4)}
		var operation string
		switch m[2] {
		case "+":
			operation = "add"
		case "-":
			operation = "subtract"
		case "*", "×":
			operation = "multiply"
		case "/", "÷":
			operation = "divide"
		}
		value, _, err := Calculate(Arguments{Operation: operation, Operands: []Operand{{Value: m[1]}, {Value: m[3]}}})
		if err != nil {
			return true
		}
		actual, _ := new(big.Rat).SetString(value)
		stated, _ := new(big.Rat).SetString(m[4])
		if actual.Cmp(stated) != 0 {
			return true
		}
	}
	return false
}

// A numeric assignment to a label copied from the question may not
// replace the tool row. Independent labels and version strings are prose.
func assignsRequestedValue(question, s string) bool {
	m := assertion.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	label := m[1]
	if i := strings.LastIndex(label, "的"); i >= 0 {
		label = label[i:]
	}
	return label != "" && strings.Contains(question, label)
}

var ratioAssignment = regexp.MustCompile(`(?:^|[为是=:])\s*[+-]?[0-9][0-9.,]*\s*%[。.]?$`)
var bareNumber = regexp.MustCompile(`^[+-]?[0-9０-９][0-9０-９.,]*[。.]?$`)

// Only actual calculator steps constrain unquoted scalars. A ratio must
// not suppress unrelated quantities in other columns or explanatory prose.
func present(_ context.Context, question string, steps []chat.ToolStep, _ *citation.Registry) tool.Presentation {
	// Precision checks apply to the adapter's own result label and
	// mathematical result forms. Unrelated prose may contain numbers.
	percent, attempted := false, false
	for _, step := range steps {
		if step.Name == Name {
			attempted = true
			percent = percent || step.Input == "" || step.Input == "percentage" || step.Input == "percent_change"
		}
	}
	if !attempted {
		return tool.Presentation{}
	}
	return tool.Presentation{RejectClaim: func(s string) bool {
		plain := strings.Trim(s, " *_~")
		if !scalar.MatchString(plain) {
			return false
		}
		plain = normalizedMath(plain)
		return strings.Contains(plain, resultLabel) || bareNumber.MatchString(plain) || conflictingEquation(plain) || assignsRequestedValue(question, plain) || percent && ratioAssignment.MatchString(plain)
	}}
}

// Use validated operands only. Numeric and unit syntax cannot inject Markdown columns.
func expression(a Arguments) string {
	values := make([]string, len(a.Operands))
	for i, x := range a.Operands {
		values[i] = x.Value + x.Unit
	}
	switch a.Operation {
	case "add":
		return strings.Join(values, " + ")
	case "subtract":
		return strings.Join(values, " − ")
	case "multiply":
		return strings.Join(values, " × ")
	case "divide":
		return strings.Join(values, " ÷ ")
	}
	return a.Operation + "(" + strings.Join(values, ", ") + ")"
}

// Short mathematical captions are derived from executed operations only.
func operationLabel(operation string) string {
	switch operation {
	case "percentage":
		return "比例"
	case "percent_change":
		return "变化率"
	case "average":
		return "平均值"
	case "sum", "add":
		return "和"
	case "multiply":
		return "积"
	default:
		return ""
	}
}

// ForTurn offers calculation when the question or an authorized document can supply operands.
func ForTurn(question string, store *evidence.Store, hasDocuments bool) tool.Entry {
	entry := New(question, store)
	if !hasDocuments && !strings.ContainsAny(question, "0123456789") {
		entry.Unavailable = "本轮没有计算输入。"
	}
	return entry
}

func New(question string, store *evidence.Store) tool.Entry {
	return tool.Entry{
		Contract:   tool.Contract{Category: tool.Local, Label: "计算数据", Inputs: map[string]string{"left": "number", "right": "number"}, Outputs: map[string]string{"value": "number"}, MatchSource: matchOperand, DerivedOutput: "value", DerivedLabel: resultLabel, OperationLabel: operationLabel, Present: present, Guide: "精确运算调用 calculate，原文操作数用 bind_evidence 返回的 F 编号，计划参数 left/right 绑定前两项。不得自行猜测来源编号或单位。"},
		Definition: definition(),
		Prepare: func(raw string) (tool.Call, tool.Result) {
			var q Arguments
			bad := tool.Invalid(tool.InvalidArgument, invalid.Error())
			if len(raw) > 8192 || !tool.DecodeStrictJSON(raw, &q) {
				return tool.Call{}, bad
			}
			var parents []string
			for i := range q.Operands {
				o := &q.Operands[i]
				o.Value = evidence.SignedDecimal(o.Value)
				if o.Source == "" {
					if !evidence.HasNumber(question, o.Value, o.Unit) {
						return tool.Call{}, tool.Invalid(tool.IncompleteNumber, "请按当前问题逐字核对完整数字和单位。")
					}
					continue
				}
				if store == nil {
					return tool.Call{}, bad
				}
				f, ok := store.Get(o.Source)
				if !ok {
					return tool.Call{}, tool.Invalid(tool.SourceInvalidated, "请先取得有效的事实编号。")
				}
				if !f.SupportsUse(tool.DirectiveText(question)) {
					return tool.Call{}, tool.Invalid(tool.AmbiguousEvidence, "请核对原文标签与请求字段。")
				}
				if f.Kind != "number" || f.Value != o.Value {
					return tool.Call{}, tool.Invalid(tool.IncompleteNumber, "请使用已登记的完整数值。")
				}
				if f.Unit != o.Unit {
					return tool.Call{}, tool.Invalid(tool.UnitMismatch, mismatchedUnits.Error())
				}
				parents = append(parents, f.ID)
			}
			b, _ := json.Marshal(q)
			return tool.Call{Key: tool.ArgumentsKey{Text: string(b)}, Input: q.Operation, Progress: "正在计算", Execute: func(ctx context.Context, _ int) tool.Result {
				if ctx.Err() != nil {
					return tool.Result{Status: "cancelled"}
				}
				value, unit, err := Calculate(q)
				if errors.Is(err, mismatchedUnits) {
					return tool.Invalid(tool.UnitMismatch, err.Error())
				}
				if err != nil {
					return bad
				}
				return tool.Result{Status: "ok", Expression: expression(q), Data: []string{value + unit}, Message: value + unit, Parents: parents, Outputs: map[string]string{"value": value, "unit": unit}}
			}}, tool.Result{}
		},
		Step: func(c tool.Call, r tool.Result) (string, string) { return c.Input, r.Message },
	}
}

func matchOperand(args map[string]json.RawMessage, key, id string) bool {
	var list []Operand
	index := 0
	if key == "right" {
		index = 1
	} else if key != "left" {
		return false
	}
	return json.Unmarshal(args["operands"], &list) == nil && index < len(list) && list[index].Source == id
}

var definition = budget.StaticTool(Name, "十进制运算。用户原文数字直接填 value 和 unit，文档或前置结果必须同时填 sourceId=F编号。percentage 为前者占后者百分比，percent_change 为从前者到后者的变化率，compare 输出 -1/0/1，百分数相减用百分点。计划的 left、right 分别对应前两个操作数。", map[string]*schema.ParameterInfo{
	"operation": {Type: schema.String, Enum: slices.Clone(operations), Required: true}, "operands": {Type: schema.Array, Required: true, ElemInfo: &schema.ParameterInfo{Type: schema.Object, SubParams: map[string]*schema.ParameterInfo{
		"value": {Type: schema.String, Required: true}, "unit": {Type: schema.String}, "sourceId": {Type: schema.String},
	}}},
})
