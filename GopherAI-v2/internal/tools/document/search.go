package document

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/markdown"
	"GopherAI/model"
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

type Reader interface {
	Retrieve(context.Context, int64, []rag.Snapshot, string, rag.Strategy) (rag.Recall, error)
	PinnedMetadata(context.Context, int64, []uint) ([]model.Document, error)
	LoadSections(context.Context, int64, []uint) ([]rag.Snapshot, error)
	LoadShortContent(context.Context, int64, uint) (string, error)
}

type Search struct {
	compareFiles    bool
	reader          Reader
	record          func(chat.Citation) chat.Citation
	owner           int64
	ids             []uint
	selected        bool
	snapshots       map[uint]rag.Snapshot
	paths           map[uint]map[int]markdown.Context
	names           []tool.DocumentName
	sentCatalog     bool
	seen            map[uint]map[int]bool
	exhausted       bool
	keywordSearches int
}

func NewSearch(reader Reader, record func(chat.Citation) chat.Citation, owner int64, selected bool, ids []uint) *Search {
	return &Search{
		reader: reader, record: record, owner: owner, selected: selected, ids: slices.Clone(ids),
		snapshots: make(map[uint]rag.Snapshot),
	}
}

func (d *Search) CatalogDocumentIDs() []uint {
	if !d.sentCatalog {
		return nil
	}
	ids := make([]uint, 0, len(d.names))
	for _, doc := range d.names {
		ids = append(ids, doc.ID)
	}
	return ids
}

func (d *Search) Execute(ctx context.Context, args Query) tool.Result {
	degraded := false
	result := d.retrieve(ctx, args, &degraded)
	result.Degraded = degraded
	return result
}

// Candidates are private to the worker. Only the ordered merge touches the shared catalog and citation registry.
func (d *Search) candidates(ctx context.Context, args Query) tool.Result {
	view := *d
	view.snapshots = maps.Clone(d.snapshots)
	view.paths = maps.Clone(d.paths)
	view.seen = make(map[uint]map[int]bool)
	for k, positions := range d.seen {
		view.seen[k] = maps.Clone(positions)
	}
	view.record = func(c chat.Citation) chat.Citation { return c }
	r := view.Execute(ctx, args)
	r.Merge = &tool.Deferred{Apply: func(out *tool.Result) {
		if view.sentCatalog {
			d.sentCatalog = true
			d.names = view.names
		}
		maps.Copy(d.snapshots, view.snapshots)
		if d.paths == nil {
			d.paths = make(map[uint]map[int]markdown.Context)
		}
		maps.Copy(d.paths, view.paths)
		if d.seen == nil {
			d.seen = make(map[uint]map[int]bool)
		}
		for k, v := range view.seen {
			if d.seen[k] == nil {
				d.seen[k] = make(map[int]bool)
			}
			maps.Copy(d.seen[k], v)
		}
		if args.SectionID == 0 && (len(args.IDs) == 0 || len(args.IDs) == len(d.ids)) {
			d.keywordSearches++
		}
		d.exhausted = d.exhausted || view.exhausted || d.allReturned()
		for i, c := range out.Documents {
			out.Documents[i] = d.record(c)
		}
	}}
	return r
}
func (d *Search) retrieve(ctx context.Context, args Query, degraded *bool) tool.Result {
	if len(d.ids) == 0 {
		d.exhausted = true
		if d.selected {
			return tool.Result{Status: "empty_scope", Message: "指定的资料已不可用，请重新选择资料或改用全部资料。"}
		}
		return tool.Result{Status: "no_document", Message: "当前没有可用资料，请先上传文档。"}
	}
	ids := d.ids
	if len(args.IDs) != 0 {
		ids = args.IDs
		for _, id := range ids {
			if !slices.Contains(d.ids, id) {
				return d.withCatalog(ctx, "out_of_scope", "文件不在本轮资料范围中。")
			}
		}
	}
	missing := make([]uint, 0, len(ids))
	for _, id := range ids {
		if _, available := d.snapshots[id]; !available {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		loaded, err := d.reader.LoadSections(ctx, d.owner, missing)
		if err != nil {
			return documentReadError()
		}
		for _, snapshot := range loaded {
			d.snapshots[snapshot.Document.ID] = snapshot
		}
	}
	targets := make([]rag.Snapshot, 0, len(ids))
	for _, id := range ids {
		targets = append(targets, d.snapshots[id])
	}
	if d.compareFiles && len(targets) > 1 {
		args.Strategy = args.Strategy.ForComparison()
	}
	var matches []rag.Match
	filtered := false
	if args.SectionID != 0 {
		matches = rag.Neighbors(targets[0], args.SectionID, args.Radius)
		if len(matches) == 0 {
			return tool.Result{Status: "no_match", Message: "这份文件没有该段落，请先通过关键词定位。"}
		}
	} else {
		if len(ids) == len(d.ids) {
			d.keywordSearches++
		}
		recall, err := d.reader.Retrieve(ctx, d.owner, targets, args.Text, args.Strategy)
		if err != nil {
			return documentReadError()
		}
		*degraded = recall.Timing.Degraded
		filtered, matches = recall.Filtered, recall.Matches
	}
	result := tool.Result{Status: "ok"}
	if !filtered && len(matches) == 0 && len(targets) == 1 && targets[0].Document.SizeBytes <= rag.MaxShortDocumentBytes {
		doc := targets[0].Document
		content, err := d.reader.LoadShortContent(ctx, d.owner, doc.ID)
		if err != nil {
			return documentReadError()
		}
		matches = rag.MatchShortDocument(doc, content)
		if len(matches) > 0 {
			result.Message = "关键词未命中。返回全份短文档，可按行查找依据。"
		}
	}
	if len(matches) == 0 {
		if d.keywordSearches >= 2 && len(ids) == len(d.ids) {
			return d.withCatalog(ctx, "no_match", "全范围补查未命中。可结合已有结果判断是否调整查询，缺少依据时请明确说明。")
		}
		if filtered {
			return d.withCatalog(ctx, "no_match", "资料缺少能回答该问题的依据。请核对所问属性，不能只凭相关主题推断。")
		}
		miss := d.withCatalog(ctx, "no_match", "本轮资料中未找到相关段落。")
		if miss.Status == "no_match" && !d.exhausted {
			miss.Data = headingHints(targets)
			if len(miss.Data) > 0 {
				miss.Message += "以下是本次搜索范围的标题数据，仅用于选择检索词，不是答案依据。可以换词再查。"
			}
		}
		return miss
	}
	if d.seen == nil {
		d.seen = make(map[uint]map[int]bool)
	}
	added := false
	for _, match := range matches {
		if d.seen[match.DocumentID] == nil {
			d.seen[match.DocumentID] = make(map[int]bool)
		}
		positions := d.seen[match.DocumentID]
		if !positions[match.Position] && !positions[-1] {
			added = true
		}
		positions[match.Position] = true
		if d.paths == nil {
			d.paths = make(map[uint]map[int]markdown.Context)
		}
		if _, ok := d.paths[match.DocumentID]; !ok && match.Position >= 0 {
			d.paths[match.DocumentID] = rag.HeadingContexts(d.snapshots[match.DocumentID])
		}
		ref := d.record(chat.Citation{
			Headings:   d.paths[match.DocumentID][match.Position],
			DocumentID: match.DocumentID, FileName: match.FileName, SectionID: match.DocumentSection.ID,
			Heading: match.Heading, StartLine: match.StartLine, EndLine: match.EndLine, Excerpt: match.Text,
		})
		result.Documents = append(result.Documents, ref)
	}
	// Only a full-scope comparison may disclose the other authorized file.
	// Use the already pinned snapshots. A file name is a lookup hint, not evidence.
	if d.compareFiles && len(d.ids) == 2 && len(ids) == 2 && d.ids[0] != d.ids[1] &&
		args.SectionID == 0 && d.keywordSearches == 1 && !filtered && added {
		for _, id := range d.ids {
			if len(d.seen[id]) != 0 {
				continue
			}
			a, b := d.snapshots[d.ids[0]].Document, d.snapshots[d.ids[1]].Document
			if a.ID != d.ids[0] || b.ID != d.ids[1] {
				break
			}
			d.names = []tool.DocumentName{{ID: a.ID, FileName: a.FileName}, {ID: b.ID, FileName: b.FileName}}
			d.sentCatalog = true
			result.Files = []tool.DocumentName{{ID: id, FileName: d.snapshots[id].Document.FileName}}
			result.Message = "仅命中一份资料。files 是另一份尚未命中的资料，请用其 id 作为 documentIds 定向补查一次。逐份引用查到的原文，不把转述当作另一份的证据。"
			break
		}
	}
	if d.allReturned() {
		d.exhausted = true
		result.Message = "本轮可查资料已全部返回。请直接依据原文判断，缺少依据请明确说明。"
	} else if !added {
		result.Message = "未增加新段落。请使用已有证据，只有明确缺少其他信息时才定向补查。"
	}
	return result
}

// 短文全文的位置为 -1。指定文件查完不代表整个会话范围已查完。
func (d *Search) allReturned() bool {
	for _, id := range d.ids {
		positions := d.seen[id]
		if positions[-1] {
			continue
		}
		sections := d.snapshots[id].Sections
		if len(sections) == 0 || len(positions) < len(sections) {
			return false
		}
	}
	return true
}

func documentReadError() tool.Result {
	return tool.Result{Status: "read_error", Message: "暂时无法读取文档，请重试。"}
}

func (d *Search) loadNames(ctx context.Context) error {
	if d.names == nil {
		docs, err := d.reader.PinnedMetadata(ctx, d.owner, d.ids)
		if err != nil {
			return err
		}
		d.names = make([]tool.DocumentName, 0, len(docs))
		byID := make(map[uint]string, len(docs))
		for _, doc := range docs {
			byID[doc.ID] = doc.FileName
		}
		for _, id := range d.ids {
			if name, ok := byID[id]; ok {
				d.names = append(d.names, tool.DocumentName{ID: id, FileName: name})
			}
		}
	}
	return nil
}

func (d *Search) NamesSource(ctx context.Context, question string) bool {
	if len(d.ids) == 0 || !(strings.Contains(question, "按照") || strings.Contains(question, "按") ||
		strings.Contains(question, "根据") || strings.Contains(question, "里") && !tool.FileConcept(question) ||
		strings.Contains(question, "写明") || strings.Contains(question, "提到") || strings.Contains(question, "引用") ||
		(strings.Contains(question, "从") && strings.Contains(question, "查"))) {
		return false
	}
	if err := d.loadNames(ctx); err != nil {
		return false
	}
	question = strings.ToLower(question)
	// 仅在明确指定资料范围时，识别“根据…回答”中省略前缀的文件名。
	var suffix string
	if d.selected {
		if _, rest, ok := strings.Cut(question, "根据"); ok {
			if name, _, ok := strings.Cut(rest, "回答"); ok {
				name = strings.Trim(strings.TrimSpace(name), "《》")
				if utf8.RuneCountInString(name) >= 4 {
					suffix = name
				}
			}
		}
	}
	if match := namedSuffix.FindStringSubmatch(strings.TrimSpace(question)); len(match) == 2 {
		suffix = match[1]
	}
	for _, doc := range d.names {
		title := strings.ToLower(strings.TrimSuffix(doc.FileName, filepath.Ext(doc.FileName)))
		if title != "" && (strings.Contains(question, title) || (suffix != "" && strings.HasSuffix(title, suffix))) {
			return true
		}
	}
	return false
}

func (d *Search) withCatalog(ctx context.Context, status, message string) tool.Result {
	if err := d.loadNames(ctx); err != nil {
		return documentReadError()
	}
	d.sentCatalog = true
	return tool.Result{Status: status, Message: message, Files: d.names}
}

func ExplicitReference(route tool.Routing) bool {
	question := route.Text
	switch route.Document {
	case tool.Forbidden:
		return false
	case tool.Required:
		return true
	}
	if tool.FileConcept(question) {
		return false
	}
	for _, phrase := range []string{
		"资料里", "资料中", "文档里", "文档中", "我上传的资料", "我上传的文档", "我上传的文件",
		"文档有没有", "资料有没有", "文档是否", "资料是否", "文档写明", "资料写明", "文档写了", "资料写了", "文档提到", "资料提到",
		"哪份资料", "哪份文档", "两份文件", "多份文件", "两份文档", "两份资料", "对比文件", "比较文件", "文件写的", "文件里", "文件中", "按资料", "按文档",
		"已选资料", "所选资料", "当前资料", "根据资料", "根据文档", "查资料", "查文档",
	} {
		if strings.Contains(question, phrase) {
			return true
		}
	}
	return false
}

// Reuse pinned, authorized snapshots. Hints grant neither citations nor facts.
func headingHints(docs []rag.Snapshot) []string {
	var hints []string
	positions := make([]int, len(docs))
	for len(hints) < 8 {
		before := len(hints)
		for index, doc := range docs {
			for positions[index] < min(24, len(doc.Sections)) {
				title := strings.TrimSpace(doc.Sections[positions[index]].Heading)
				positions[index]++
				if title == "" || len(title) > 120 || utf8.RuneCountInString(title) > 40 || slices.Contains(hints, title) {
					continue
				}
				hints = append(hints, title)
				if len(hints) == 8 {
					return hints
				}
				break
			}
		}
		if len(hints) == before {
			break
		}
	}
	return hints
}
