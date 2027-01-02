package document

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Called during sequential admission, before any worker starts. Never fetch
// metadata for display or echo model-supplied query text.
func (d *Search) progress(q Query) string {
	const generic = "正在查找相关资料"
	ids := q.IDs
	if len(ids) == 0 {
		ids = d.ids
	}
	if len(ids) == 0 {
		return generic
	}
	for _, id := range ids {
		if !slices.Contains(d.ids, id) {
			return generic
		}
	}
	const target = "查找资料"
	if len(ids) > 1 {
		return fmt.Sprintf("%d 份资料 · %s", len(ids), target)
	}
	label := fmt.Sprintf("资料 %d", slices.Index(d.ids, ids[0])+1)
	for _, file := range d.names {
		if file.ID == ids[0] && file.FileName != "" {
			label = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
					return -1
				}
				return r
			}, file.FileName)
			if name := []rune(label); len(name) > 48 {
				label = string(name[:45]) + "…"
			}
			break
		}
	}
	return label + " · " + target
}
