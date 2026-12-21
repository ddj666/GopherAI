package planner

import (
	"GopherAI/internal/domain/chat"
	"cmp"
	"regexp"
	"slices"
	"strings"
)

type Fee struct {
	Owner, Value, Text           string
	Ref                          chat.Citation
	Revised, Withdrawn, Conflict bool
}

var feeMarker = regexp.MustCompile(`报名费|免费报名|免收报名费|(?:^|[^0-9])0元报名`)
var withdrawn = regexp.MustCompile(`不再|取消|撤销|失效|作废|不免|不免费|停止|不享受|不提供|已结束|不适用`)
var oldPrice = regexp.MustCompile(`原(?:定|来|先)?(?:活动)?(?:报名费|收费|免费报名)|旧报名费|此前|之前`)
var revision = regexp.MustCompile(`现(?:在|已)?(?:调整|改|变更|收费|报名)|调整为|改为|变更为|最新报名费|当前报名费`)
var amount = regexp.MustCompile(`(?:报名费(?:用)?|调整为|改为|收费|变更为)(?:现|已经|已|调整为|改为|变更为|为|是|收取|每人|人民币|每位|每名|仅需|共|需|[:：¥￥])*(\d+(?:\.\d+)?|[零一二三四五六七八九十百千万两]+)(?:元|块|人民币|$)`)
var additional = regexp.MustCompile(`(?:或|和|、|及)(\d+(?:\.\d+)?)元`)
var free = regexp.MustCompile(`免费报名|免收报名费|免报名费|报名费(?:用)?[:：为是]*(?:免费|免收)|(?:^|[^0-9])0元报名`)

var otherFee = regexp.MustCompile(`餐费|保险费|住宿费|交通费|培训费|材料费|服务费|门票|车费|场地费|手续费|其他费用|资料费`)
var followPrice = regexp.MustCompile(`^(?:现|已|该标准|该费用|该价格|该金额|原标准|调整为|改为|变更为|标准已)`)

// Each passage carries its own immediate fee context. Only explicit changes
// or withdrawals can supersede earlier statements in that passage.
func passageFee(r Requirement, ref chat.Citation, set map[string]bool) Fee {
	var best Fee
	var owner string
	previous := false
	section := 0
	for _, p := range LocalFacts(ref, set) {
		if p.Section != section {
			previous = false
			section = p.Section
		}
		text := strings.Join(strings.Fields(p.Text), "")
		if !p.Matches(r) || otherFee.MatchString(text) && !feeMarker.MatchString(text) {
			previous = false
			continue
		}
		if NormalizeFactField(ref.Heading) == "报名费用" && !feeMarker.MatchString(text) && !previous {
			text = "报名费：" + text
		}
		change := revision.MatchString(text)
		cancel := withdrawn.MatchString(text)
		related := previous && owner == p.Owner && followPrice.MatchString(text)
		previous = feeMarker.MatchString(text) || related && (change || cancel)
		owner = p.Owner
		if !previous {
			continue
		}
		f := Fee{Ref: ref, Text: p.Text, Revised: change, Owner: owner}
		if cancel {
			f.Withdrawn = true
		} else {
			if negative.MatchString(text) || oldPrice.MatchString(text) && !change {
				continue
			}
			if change && oldPrice.MatchString(text) {
				text = text[revision.FindStringIndex(text)[0]:]
			}
			if strings.HasPrefix(text, "0元报名") {
				f.Value = "0元"
			} else if m := amount.FindStringSubmatch(text); m != nil {
				f.Value = m[1] + "元"
				if other := additional.FindStringSubmatch(text); other != nil && other[1] != m[1] {
					f.Conflict = true
				}
			} else if free.MatchString(text) {
				f.Value = "免费"
			} else {
				continue
			}
		}
		if best.Owner != "" && owner != "" && best.Owner != owner {
			return Fee{Conflict: true}
		}
		if change || cancel || best.Text == "" {
			best = f
		} else if best.Value != f.Value || f.Conflict {
			best.Conflict = true
		}
	}
	return best
}

// Resolution is independent of tool completion order. Line order only
// establishes precedence for an explicit change in the same document.
func ResolveFee(r Requirement, refs []chat.Citation, set map[string]bool) Fee {
	var events []Fee
	owner := ""
	for _, ref := range refs {
		f := passageFee(r, ref, set)
		if f.Conflict {
			return Fee{Conflict: true}
		}
		if f.Text == "" {
			continue
		}
		if f.Owner != "" {
			if owner != "" && owner != f.Owner {
				return Fee{Conflict: true}
			}
			owner = f.Owner
		}
		events = append(events, f)
	}
	slices.SortFunc(events, func(a, b Fee) int {
		return cmp.Or(cmp.Compare(a.Ref.DocumentID, b.Ref.DocumentID), cmp.Compare(a.Ref.StartLine, b.Ref.StartLine), strings.Compare(a.Text, b.Text))
	})
	var best Fee
	var current []Fee
	for _, f := range events {
		if n := len(current); n > 0 && (f.Revised || f.Withdrawn) {
			for n > 0 && current[n-1].Ref.DocumentID == f.Ref.DocumentID && current[n-1].Ref.EndLine > 0 && current[n-1].Ref.EndLine < f.Ref.StartLine {
				n--
			}
			current = current[:n]
		}
		current = append(current, f)
	}
	for _, f := range current {
		if f.Withdrawn {
			return f
		}
		if best.Text == "" || f.Revised && !best.Revised {
			best = f
		} else if best.Revised == f.Revised && best.Value != f.Value {
			best.Conflict = true
		}
	}
	if best.Conflict {
		best.Value = ""
	}
	return best
}
