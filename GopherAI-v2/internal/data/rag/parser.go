package rag

import (
	"GopherAI/model"
	"strings"
)

const MaxSectionChars = 1000

func normalizeLines(text string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(text, "\uFEFF"))
}

func Split(text string, markdown bool) []model.DocumentSection {
	var sections []model.DocumentSection
	var body strings.Builder
	var heading string
	var start, end, chars int
	var awaitingContent bool

	flush := func() {
		if body.Len() == 0 {
			return
		}
		sections = append(sections, model.DocumentSection{
			Position: len(sections), Heading: heading, StartLine: start, EndLine: end, Text: body.String(),
		})
		body.Reset()
		chars = 0
	}
	var fence string
	for i, line := range strings.Split(normalizeLines(text), "\n") {
		trimmed := strings.TrimSpace(line)
		headingLine := false
		if markdown {
			switch {
			case fence != "" && strings.HasPrefix(trimmed, fence):
				fence = ""
			case fence == "" && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")):
				fence = trimmed[:3]
			case fence == "":
				if title, ok := markdownTitle(trimmed); ok {
					flush()
					heading = title
					headingLine = true
					awaitingContent = true
				}
			}
		}
		if trimmed == "" {
			if !awaitingContent {
				flush()
			}
			continue
		}
		if !headingLine {
			awaitingContent = false
		}
		runes := []rune(line)
		for len(runes) > 0 {
			lineBreaks := i + 1 - end
			if chars > 0 && chars+lineBreaks+len(runes) > MaxSectionChars {
				flush()
			}
			if chars == 0 {
				start = i + 1
			} else {
				body.WriteString(strings.Repeat("\n", lineBreaks))
				chars += lineBreaks
			}
			count := min(MaxSectionChars-chars, len(runes))
			body.WriteString(string(runes[:count]))
			chars += count
			end = i + 1
			runes = runes[count:]
			if len(runes) > 0 {
				flush()
			}
		}
	}
	flush()
	return sections
}

func markdownTitle(line string) (string, bool) {
	level := len(line) - len(strings.TrimLeft(line, "#"))
	if level < 1 || level > 6 || level >= len(line) || !strings.ContainsRune(" \t", rune(line[level])) {
		return "", false
	}
	title := []rune(strings.TrimSpace(line[level:]))
	return string(title[:min(len(title), 160)]), true
}
