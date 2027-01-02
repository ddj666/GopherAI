package document

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/document"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

type Query struct {
	RequiredFields []string
	Text           string
	IDs            []uint
	Strategy       rag.Strategy
	SectionID      uint
	Radius         int
}

func ParseArguments(raw string) (Query, tool.Result) {
	var args struct {
		RequiredFields []string          `json:"requiredFields"`
		Query          string            `json:"query"`
		DocumentIDs    []json.RawMessage `json:"documentIds"`
		Strategy       rag.Strategy      `json:"strategy"`
		SectionID      uint              `json:"sectionId"`
		ContextRadius  *int              `json:"contextRadius"`
	}
	if !tool.DecodeStrictJSON(raw, &args) || len(args.DocumentIDs) > document.MaxDocuments {
		return invalidDocumentArguments("请传 query 来搜索，可附 documentIds 数组。查看相邻段落时只传一个 documentIds 和 sectionId。")
	}
	if !tool.ValidFields(args.RequiredFields) {
		return invalidDocumentArguments("请逐项填写原文字段，最多 16 项。")
	}
	query := Query{
		RequiredFields: args.RequiredFields,
		Text:           strings.Join(strings.Fields(args.Query), " "),
		Strategy:       args.Strategy, SectionID: args.SectionID,
	}
	for _, rawID := range args.DocumentIDs {
		value := string(rawID)
		if strings.HasPrefix(value, "\"") && json.Unmarshal(rawID, &value) != nil {
			return invalidDocumentArguments("请使用检索结果给出的文件 ID。")
		}
		id, ok := document.ParseID(value)
		if !ok {
			return invalidDocumentArguments("请使用检索结果给出的文件 ID。")
		}
		query.IDs = append(query.IDs, id)
	}
	slices.Sort(query.IDs)
	query.IDs = slices.Compact(query.IDs)
	if query.SectionID != 0 {
		query.Radius = 1
		if args.ContextRadius != nil {
			query.Radius = *args.ContextRadius
		}
		switch {
		case len(query.IDs) != 1:
			return invalidDocumentArguments("查看相邻段落时 documentIds 只填该段落所属的一个文件 ID。")
		case query.Text != "" || query.Strategy != "":
			return invalidDocumentArguments("查看相邻段落时请移除 query 和 strategy，仅保留 documentIds、sectionId 和可选的 contextRadius。")
		case query.Radius < 0 || query.Radius > 2:
			return invalidDocumentArguments("相邻段落范围 contextRadius 只能填 0、1 或 2。")
		}
		return query, tool.Result{}
	}
	if query.Text == "" || len([]rune(query.Text)) > 500 || args.ContextRadius != nil {
		return invalidDocumentArguments("需要有效的文档检索词。")
	}
	switch query.Strategy {
	case "":
		query.Strategy = rag.Coverage
	case rag.Relevance, rag.Coverage:
	default:
		return invalidDocumentArguments("检索策略只能是 relevance 或 coverage。")
	}
	if len(query.IDs) == 1 {
		query.Strategy = rag.Relevance
	}
	return query, tool.Result{}
}

func invalidDocumentArguments(message string) (Query, tool.Result) {
	return Query{}, tool.Result{Status: "invalid", Message: message}
}

func (args Query) cacheKey(scope []uint) string {
	// 仅补全缓存键，实际检索仍使用原始范围与权限检查。
	if len(args.IDs) == 0 && len(scope) > 0 {
		args.IDs = slices.Clone(scope)
		slices.Sort(args.IDs)
		if len(args.IDs) == 1 {
			args.Strategy = rag.Relevance
		}
	}
	var b strings.Builder
	for _, id := range args.IDs {
		b.WriteString(strconv.FormatUint(uint64(id), 10))
		b.WriteByte(',')
	}
	b.WriteByte('|')
	if args.SectionID != 0 {
		b.WriteString(strconv.FormatUint(uint64(args.SectionID), 10))
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(args.Radius))
	} else {
		b.WriteString(string(args.Strategy))
		b.WriteByte(':')
		b.WriteString(strings.ToLower(args.Text))
	}
	return b.String()
}

func (args Query) label() string {
	if args.SectionID != 0 {
		return "段落 " + strconv.FormatUint(uint64(args.SectionID), 10) + " · 前后 " + strconv.Itoa(args.Radius) + " 段"
	}
	if len(args.IDs) == 0 {
		return args.Text + " · " + string(args.Strategy)
	}
	ids := make([]string, 0, len(args.IDs))
	for _, id := range args.IDs {
		ids = append(ids, strconv.FormatUint(uint64(id), 10))
	}
	return args.Text + " · 文件 " + strings.Join(ids, ", ") + " · " + string(args.Strategy)
}
