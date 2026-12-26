package citation

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const sourcePrefix = `(?:来源[ \t]*[:：][ \t]*)?`

var citationPattern = regexp.MustCompile(`[\[【［〔][ \t]*` + sourcePrefix + `D[0-9]+[ \t]*[\]】］〕]`)

type position struct {
	documentID uint
	sectionID  uint
	startLine  int
	endLine    int
	excerpt    string
}

type weatherSource struct {
	city string
	ref  string
}

type Registry struct {
	allowed        []uint
	references     []chat.Citation
	byPosition     map[position]int
	weatherSources []weatherSource
	named          map[string]string
}

func New(allowed []uint) *Registry {
	return &Registry{allowed: slices.Clone(allowed), byPosition: make(map[position]int)}
}

func (d *Registry) Add(ref chat.Citation) chat.Citation {
	key := position{documentID: ref.DocumentID, sectionID: ref.SectionID, excerpt: ref.Excerpt}
	if ref.SectionID == 0 {
		key.startLine, key.endLine = ref.StartLine, ref.EndLine
	}
	if index, exists := d.byPosition[key]; exists {
		return d.references[index]
	}
	ref.ID = "D" + strconv.Itoa(len(d.references)+1)
	d.byPosition[key] = len(d.references)
	d.references = append(d.references, ref)
	// 文件名只是附加校验，仍然只允许本轮已检索的编号。
	if ref.FileName != "" && slices.Contains(d.allowed, ref.DocumentID) && !strings.ContainsAny(ref.FileName, "[]【】［］〔〕") {
		if d.named == nil {
			d.named = make(map[string]string)
		}
		d.named["["+ref.FileName+" "+ref.ID+"]"] = "[" + ref.ID + "]"
	}
	return ref
}

// 即使号码没有标注字段名，也保留可能是短号、分机或带区号的原文供模型核对。
var contactClue = regexp.MustCompile(`(?i)电话|手机|拨打|热线|联系|座机|分机|转接|tel|phone|[零〇一二三四五六七八九幺]{3}|[\p{N}][\p{N} ().（）+－-]*[\p{N}][\p{N}]`)

func (d *Registry) MissingPhone() bool {
	for _, ref := range d.references {
		if contactClue.MatchString(ref.Excerpt) {
			return false
		}
	}
	return len(d.references) > 0
}

func (d *Registry) DocumentIDs() []uint {
	ids := make([]uint, 0, len(d.references))
	for _, ref := range d.references {
		ids = append(ids, ref.DocumentID)
	}
	return ids
}

func (d *Registry) RecordWeather(city, ref string) {
	d.weatherSources = append(d.weatherSources, weatherSource{city, ref})
}

func ContainsMarker(text string) bool { return citationPattern.MatchString(text) }

func WithoutDocumentMarkers(content string) string {
	return citationPattern.ReplaceAllString(content, "")
}

func citationID(marker string) string {
	return strings.TrimRight(marker[strings.IndexByte(marker, 'D'):], "]】］〕 \t")
}

func (d *Registry) Resolve(id string) *chat.Citation {
	for i := range d.references {
		ref := &d.references[i]
		if ref.ID == id && slices.Contains(d.allowed, ref.DocumentID) {
			return ref
		}
	}
	return nil
}

func (d *Registry) Clean(text string) (string, int) {
	if strings.Contains(text, "[") {
		for marker, id := range d.named {
			text = strings.ReplaceAll(text, marker, id)
		}
	}

	invalid := 0
	clean := citationPattern.ReplaceAllStringFunc(text, func(marker string) string {
		id := citationID(marker)
		if d.Resolve(id) != nil {
			return "[" + id + "]"
		}
		invalid++
		return ""
	})
	return clean, invalid
}

func (d *Registry) Sources(answer string) []chat.Citation {
	var citations []chat.Citation
	seen := make(map[string]bool)
	add := func(id string) {
		if ref := d.Resolve(id); ref != nil && !seen[id] {
			citations = append(citations, *ref)
			seen[id] = true
		}
	}
	for _, marker := range citationPattern.FindAllString(answer, -1) {
		add(citationID(marker))
	}
	for _, weather := range d.weatherSources {
		if location.CityInText(weather.city, answer) {
			add(weather.ref)
		}
	}
	return citations
}
