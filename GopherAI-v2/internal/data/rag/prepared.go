package rag

import (
	"GopherAI/model"
	"context"
	"path"
	"strings"
)

// PreparedDocument is immutable and belongs to one version of a document.
// No query, score, permissions or selected evidence are stored here.
type PreparedDocument struct {
	name, stem string
	sections   []preparedSection
	size       int
}
type preparedSection struct{ title, body string }

func prepareName(file string) (string, string) {
	name := normalizeSearch(file)
	return name, strings.TrimSuffix(name, path.Ext(name))
}
func prepareSection(s model.DocumentSection) preparedSection {
	return preparedSection{normalizeSearch(s.Heading), normalizeSearch(passageBody(s.Text, s.Heading))}
}
func PrepareDocument(ctx context.Context, name string, sections []model.DocumentSection) *PreparedDocument {
	if ctx.Err() != nil {
		return nil
	}
	p := &PreparedDocument{sections: make([]preparedSection, len(sections))}
	p.name, p.stem = prepareName(name)
	p.size = 96 + len(p.name) + 32*len(sections)
	for i, s := range sections {
		if ctx.Err() != nil {
			return nil
		}
		v := prepareSection(s)
		p.sections[i] = v
		p.size += len(v.title) + len(v.body)
	}
	return p
}
func (p *PreparedDocument) Bytes() int {
	if p == nil {
		return 0
	}
	return p.size
}
