package rag

import (
	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"reflect"
	"strings"
	"testing"
)

func TestV226_11(t *testing.T) {
	name := "上海活动.md"
	text := "## 杭州场\r\n\r\n### 报名信息\r\n\r\n报名费：65元。\r\n\r\n补充说明。"
	old := []model.DocumentSection{{Heading: "杭州场", StartLine: 1, EndLine: 1, Text: "## 杭州场"}, {Position: 1, Heading: "报名信息", StartLine: 3, EndLine: 5, Text: "### 报名信息\n\n报名费：65元。"}, {Position: 2, Heading: "报名信息", StartLine: 7, EndLine: 7, Text: "补充说明。"}}
	d := Snapshot{Document: model.Document{ID: 1, FileName: name}, Sections: Split(text, true)}
	paths := HeadingContexts(d)
	if !reflect.DeepEqual(old, d.Sections) || paths[2].Path[1] != "杭州场" || paths[2].Path[2] != "报名信息" {
		t.Fatal(d, paths)
	}
	for i, s := range d.Sections {
		before := retrieval.Input(name, old[i].Heading, old[i].Text)
		after := retrieval.Input(name, s.Heading, s.Text)
		if before != after || retrieval.Hash(before) != retrieval.Hash(after) {
			t.Fatal(i)
		}
		d.Sections[i].ID = uint(i + 1)
	}
	s := d.Sections[1]
	f := &fixture{rev: retrieval.Revision{DocumentID: 1, Generation: 3}}
	f.hit = retrieval.Candidate{Revision: f.rev, VectorRank: 1, Section: retrieval.Section{ID: s.ID, Position: s.Position, ContentHash: retrieval.Hash(retrieval.Input(name, s.Heading, s.Text))}}
	if _, ok := resolve(d, f.hit); !ok {
		t.Fatal("invalid vector")
	}
	r := Retriever{Index: f, Model: f, Vectors: f, Limits: retrieval.LexicalLimits{PerFile: 8, TopK: 20}, Strict: true}
	docs := []Snapshot{d}
	x, err := r.Retrieve(t.Context(), 9, docs, "报名费", Coverage)
	if err != nil || f.calls != 1 {
		t.Fatal(err, f.calls)
	}
	for _, hits := range [][]Match{Search(docs, "报名费", Coverage), x.Matches, Neighbors(d, s.ID, 0)} {
		if len(hits) == 0 || hits[0].ID != s.ID || paths[hits[0].Position].Path[1] != "杭州场" {
			t.Fatal(hits)
		}
	}
}
func TestV226_12(t *testing.T) {
	text := "## 杭州场\n### 报名信息\n~~~go\n\n## 上海场\n~~~\n\n" + strings.Repeat("字", 1000) + "## 北京场\n报名费65元。\n## 南京场\n###### 注意事项\n内容"
	d := Snapshot{Document: model.Document{FileName: "上海.md"}, Sections: Split(text, true)}
	paths := HeadingContexts(d)
	for _, s := range d.Sections {
		if s.StartLine < 10 && paths[s.Position].Path[1] != "杭州场" {
			t.Fatal(s.Position, paths)
		}
	}
	last := paths[len(paths)-1].Path
	if last[1] != "南京场" || last[2] != "" || last[5] != "注意事项" {
		t.Fatal(last)
	}
	d.Document.FileName = "上海.txt"
	if HeadingContexts(d) != nil {
		t.Fatal("plain text")
	}
}
