package tool

import (
	"GopherAI/internal/domain/document"
	"regexp"
	"strings"
)

type DocumentPolicy struct{ Compare, PerFile, Both bool }
type AnswerPolicy struct{ LineSource, Quote, List, Literal, Original, SentenceCount, Bold, Premise bool }

var eachFile = regexp.MustCompile("(?:逐个|每个|每份|逐份)(?:文件|资料|文档)")
var fileResource = regexp.MustCompile("文件|文档|资料")
var bothFiles = regexp.MustCompile("两份|每份|逐份|逐个文件|每个文件")

// Selection is permission, never an implicit requirement to visit every file.
func (r Routing) NeedsFileCoverage(count int) bool {
	return r.Document != Forbidden && (r.Files.PerFile || r.Files.Both && r.Files.Compare && count == 2)
}
func (r *Routing) readRequirements() {
	q := r.Text
	hasResource := fileResource.MatchString(q)
	r.Files = DocumentPolicy{Compare: document.AsksForComparison(q), PerFile: eachFile.MatchString(q) || hasResource && strings.Contains(q, "逐份"), Both: hasResource && bothFiles.MatchString(q)}
	r.Format = AnswerPolicy{
		LineSource: perLine.MatchString(q), Quote: strings.Contains(q, "引用块") || strings.Contains(q, "块引用"),
		List: strings.Contains(q, "列表"), Literal: strings.Contains(q, "逐字"), Original: strings.Contains(q, "原文"),
		SentenceCount: strings.Contains(q, "句话"), Bold: strings.Contains(q, "加粗"),
		Premise: strings.Contains(q, "为什么") || strings.Contains(q, "原因") || strings.Contains(q, "为何"),
	}
}

// Standalone runners may not have an application-prepared routing value.
func (r Routing) OrParse(q string) Routing {
	if !r.parsed {
		return ParseRouting(q)
	}
	return r
}

// ValidFields applies the same bounded declaration to search and late binding.
func ValidFields(fields []string) bool {
	if len(fields) > 16 {
		return false
	}
	for _, field := range fields {
		if field == "" || strings.TrimSpace(field) != field || len(field) > 100 || strings.ContainsAny(field, "|\r\n") {
			return false
		}
	}
	return true
}
