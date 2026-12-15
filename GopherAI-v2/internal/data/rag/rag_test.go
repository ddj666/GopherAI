package rag

import (
	"GopherAI/model"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitAndSearchDocument(t *testing.T) {
	text := "# 活动地点\r\n\r\n活动在杭州。\r\n\r\n# 签到\r\n上午 9 点。"
	snapshot := Snapshot{Sections: Split(text, true)}
	hits := Search([]Snapshot{snapshot}, "活动地点", Relevance)
	if len(hits) != 1 || hits[0].StartLine != 1 || hits[0].EndLine != 3 || hits[0].Text != "# 活动地点\n\n活动在杭州。" {
		t.Fatalf("title match did not preserve line numbers or original text: %+v", hits)
	}

	hits = MatchShortDocument(snapshot.Document, text)
	if len(hits) != 1 || hits[0].StartLine != 1 || hits[0].EndLine != 6 {
		t.Fatalf("short document did not return the whole text: %+v", hits)
	}

	if hits := Search([]Snapshot{snapshot}, "未曾收录", Relevance); len(hits) != 0 {
		t.Fatalf("ranking must leave fallback to its caller: %+v", hits)
	}

	longText := "活动地点在杭州。\n\n" + strings.Repeat("无关文字", 650)
	snapshot = Snapshot{Sections: Split(longText, false)}
	if hits := MatchShortDocument(snapshot.Document, longText); len(hits) != 0 {
		t.Fatalf("long document fallback returned unexpected content: %+v", hits)
	}
	if hits := Search([]Snapshot{snapshot}, "超活动地点", Relevance); len(hits) != 1 || hits[0].StartLine != 1 {
		t.Fatalf("CJK bigrams did not locate original evidence: %+v", hits)
	}
	if hits := Search([]Snapshot{snapshot}, "超活动", Relevance); len(hits) != 0 {
		t.Fatalf("single matching bigram should not be a partial hit: %+v", hits)
	}
	for _, section := range snapshot.Sections {
		if utf8.RuneCountInString(section.Text) > MaxSectionChars {
			t.Fatal("long single line exceeded the section limit")
		}
	}
}

func TestSearchRanksAcrossFiles(t *testing.T) {
	first := Snapshot{Document: model.Document{ID: 1}, Sections: Split("公交车站\n\n公交车站\n\n公交车站", false)}
	second := Snapshot{Document: model.Document{ID: 2}, Sections: Split("# 公交车站\n\n从西门出发", true)}
	hits := Search([]Snapshot{first, second}, "公交车站", Coverage)
	if len(hits) != 2 || hits[0].DocumentID != 2 || hits[1].DocumentID != 1 {
		t.Fatalf("expected the best unique matches across both files: %+v", hits)
	}
	if hits := Search([]Snapshot{first, second}, "没有收录", Coverage); len(hits) != 0 {
		t.Fatalf("no match across files must not return every file: %+v", hits)
	}
}
