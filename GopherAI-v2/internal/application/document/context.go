package document

import "context"

type Section struct {
	ID        uint   `json:"sectionId,string"`
	Position  int    `json:"position"`
	Heading   string `json:"heading"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Text      string `json:"text"`
}

func (s *Service) SectionContext(ctx context.Context, user string, doc, section uint, radius int) (string, []Section, error) {
	if radius < 0 || radius > 2 {
		return "", nil, ErrInvalidDocument
	}
	owner, err := s.repo.Owner(ctx, user)
	if err != nil {
		return "", nil, err
	}
	name, rows, err := s.repo.SectionContext(ctx, owner, doc, section, radius)
	if err != nil {
		return "", nil, err
	}
	items := make([]Section, len(rows))
	for n, row := range rows {
		items[n] = Section{ID: row.ID, Position: row.Position, Heading: row.Heading, StartLine: row.StartLine, EndLine: row.EndLine, Text: row.Text}
	}
	return name, items, nil
}
