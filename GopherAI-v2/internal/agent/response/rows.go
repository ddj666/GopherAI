package response

import (
	"strings"
	"time"
)

// ResultRow comes only from a live terminal step. The model can choose
// the ordering and layout, never a label, value or citation.
type ResultRow struct{ Step, Expression, Result string }
type ResultRows []ResultRow

func (rows ResultRows) Instruction() string {
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.Step)
	}
	return "\n精确结果仅用一行 JSON 指定布局和步骤顺序，禁止改写标签和值。layout 可取 table 或 list。示例 {\"_gopherai\":\"result_layout\",\"layout\":\"table\",\"steps\":[\"" + strings.Join(ids, "\",\"") + "\"]}。解释另起一行以“补充：”开头，不复述观测或计算。"
}

func (rows ResultRows) Render(layout string) string {
	var lines []string
	if layout == "table" {
		lines = append(lines, "| 操作 | 结果 |", "| --- | --- |")
	}
	for _, r := range rows {
		if layout == "table" {
			lines = append(lines, "| "+r.Expression+" | "+r.Result+" |")
		} else {
			lines = append(lines, "- "+r.Expression+" · "+r.Result)
		}
	}
	return strings.Join(lines, "\n")
}

// Require a permutation. A malformed or partial directive is discarded
// before publication and the default order remains available.
func (rows ResultRows) Arrange(raw string) (string, bool) {
	layout, steps, ok := layoutRequest(raw)
	if !ok || len(rows) == 0 || len(steps) != len(rows) {
		return "", false
	}
	byID := map[string]ResultRow{}
	for _, r := range rows {
		byID[r.Step] = r
	}
	var ordered ResultRows
	for _, id := range steps {
		row, ok := byID[id]
		if !ok || id == "" {
			return "", false
		}
		delete(byID, id)
		ordered = append(ordered, row)
	}
	return ordered.Render(layout), true
}

// Default never separates an operation from its value on interruption.
func (rows ResultRows) Default() string {
	if len(rows) == 1 {
		return rows[0].Expression + " · " + rows[0].Result
	}
	return rows.Render("table")
}

// TableRow accepts ordinary tables separately. A model may position a
// single result, but its operation and value are always written together.
// Multiple terminal operations require a complete StepID permutation.
func (rows ResultRows) TableRow(line string, labels []string, caption string) (string, bool) {
	if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") || len(line) < 2 {
		return line, true
	}
	cells := TableCells(line)
	resultIndex := -1
	for i, cell := range cells {
		for _, label := range labels {
			if label == "" || !strings.Contains(cell, label) {
				continue
			}
			if len(rows) != 1 || resultIndex >= 0 {
				return "", false
			}
			resultIndex = i
			break
		}
	}
	if resultIndex < 0 {
		return line, true
	}
	r := rows[0]
	if len(cells) != 2 || resultIndex != 1 {
		return "", false
	}
	op := strings.TrimSpace(cells[0])
	// An independent clock column is metadata, not an operation label.
	_, timeErr := time.Parse("15:04", op)
	if strings.TrimSpace(cells[1]) != r.Result {
		if timeErr == nil {
			return "| " + op + " | — |", true
		}
		return "", false
	}
	switch {
	case timeErr == nil:
	case caption != "" && op == caption:
		op = caption
	default:
		op = r.Expression
	}
	return "| " + op + " | " + r.Result + " |", true
}
