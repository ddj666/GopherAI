package rag

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"GopherAI/internal/domain/retrieval"
)

type rescoring interface {
	Rescore(context.Context, int64, []retrieval.Revision, []float32, []retrieval.Candidate) ([]retrieval.Candidate, error)
}

// A supplemental score is not a second vector rank. Commit the batch only
// after verifying every returned revision, section and original-text hash.
func (r Retriever) supplement(ctx context.Context, owner int64, revs []retrieval.Revision, vector []float32, pool []retrieval.Candidate, docs map[uint]Snapshot) error {
	ready := map[uint]int64{}
	for _, rev := range revs {
		ready[rev.DocumentID] = rev.Generation
	}
	var targets []retrieval.Candidate
	positions := map[uint]int{}
	for i, h := range pool {
		if h.VectorRank > 0 || ready[h.DocumentID] == 0 {
			continue
		}
		h.Generation = ready[h.DocumentID]
		positions[h.ID] = i
		targets = append(targets, h)
	}
	if len(targets) == 0 {
		return nil
	}
	client, ok := r.Vectors.(rescoring)
	if !ok {
		return errors.New("exact vector search unavailable")
	}
	bounded, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	rows, err := client.Rescore(bounded, owner, revs, vector, targets)
	if err != nil {
		return err
	}
	if len(rows) != len(targets) {
		return errors.New("incomplete score batch")
	}
	indices := make([]int, len(rows))
	for n, h := range rows {
		i, found := positions[h.ID]
		if !found || h.DocumentID != pool[i].DocumentID || h.Position != pool[i].Position || h.Generation != ready[h.DocumentID] {
			return errors.New("unexpected score scope")
		}
		h.Supplemental = true
		if _, ok := resolve(docs[h.DocumentID], h); !ok {
			return errors.New("stale score")
		}
		indices[n] = i
		delete(positions, h.ID)
	}
	for n, h := range rows {
		dst := &pool[indices[n]]
		dst.Revision = h.Revision
		dst.Section = h.Section
		dst.Supplemental = true
		dst.VectorScore = h.VectorScore
	}
	return nil
}

var identifiers = regexp.MustCompile(`[a-z]+[-_]?\d+(?:[._-][a-z0-9]+)*|\d{4}[-/]\d{1,2}[-/]\d{1,2}|(?:\d{4}年)?\d{1,2}月\d{1,2}日|\d+\.\d+(?:\.\d+)+`)

// An object name alone cannot establish a requested attribute. Match
// equivalent expressions, including explicit negative statements.
var variant = regexp.MustCompile(`[\p{Han}]{2}型`)

var clockTime = regexp.MustCompile(`(?:[0-9]{1,2}:[0-9]{2}|[0-9零〇一二两三四五六七八九十]{1,3}[点时])`)
var calendarDate = regexp.MustCompile(`^(?:[0-9]{4}[-/年])?[0-9]{1,2}[-/月][0-9]{1,2}日?$`)

var facets = []string{
	"厂商|生产商|制造商|生产厂家|厂家|制造厂|生产企业|出品方|生产方",
	"品牌|牌子|商标|品牌商",
	"外币|外汇|换汇|结汇|货币兑换|换钱",
	"折扣|打折|几折|折优惠|优惠价|折让",
	"折现|折算现金|兑付现金|折抵现金",
	"保修|质保|保固",
	"补贴|补助|津贴|补偿金|补贴款",
	"报销|实报实销|费用核销",
	"赔偿|赔付|理赔",
	"密码|口令|密钥|验证码",
	"产地|原产国|生产地",
	"投诉|申诉|举报",
	"邮编|邮政编码",
	"发票|开票|票据",
	"联系电话|电话|热线|座机|联系方式",
	"营业时间|营业时段|营业至|营业日期|开放时间|开放至|开门|关门|营业|闭馆|闭店|打烊|开馆|停止入场",
}

func attributeMatch(query, body string) bool {
	asked := false
	for _, group := range facets {
		words := strings.Split(group, "|")
		if !containsWord(query, words) {
			continue
		}
		asked = true
		if containsWord(body, words) || words[0] == "营业时间" && clockTime.MatchString(body) {
			return true
		}
	}
	return !asked
}
func containsWord(text string, words []string) bool {
	for _, w := range words {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

const semanticFloor = 0.47

// A heading can name the subject while the body supplies the date without
// repeating the field name. Only use this for explicit cross-file date queries.
func datedSubject(query, body string) bool {
	subject, ok := strings.CutSuffix(query, "日期")
	subject = strings.TrimSpace(subject)
	if !ok || len([]rune(subject)) < 2 || !strings.Contains(body, subject) {
		return false
	}
	return slices.ContainsFunc(identifiers.FindAllString(body, -1), calendarDate.MatchString)
}

// Language restrictions only conflict when the two sides explicitly name
// opposite editions. A comparison or an unqualified passage remains eligible.
var edition = regexp.MustCompile(`(?:中文|外文|英文|英语|汉语|外语|华文)(?:版|类|原版)?(?:报刊|期刊|杂志|资料|图书|书籍|文献|读物|报纸|书|教材|手册|版本)`)

func languageConflict(query, body string) bool {
	if !edition.MatchString(query) || !edition.MatchString(body) || containsWord(query, []string{"翻译", "译成", "用中文", "用英文", "用英语"}) {
		return false
	}
	language := func(text string) int {
		zh := containsWord(text, []string{"中文", "汉语", "华文", "中英文", "中外文"})
		foreign := containsWord(text, []string{"外文", "外语", "英文", "英语"})
		if zh == foreign {
			return 0
		}
		if zh {
			return 1
		}
		return -1
	}
	return language(query)*language(body) < 0
}

// Generic lost-credential questions can describe the risk instead of naming
// the procedure. Require the remedy and a credential in the same passage.
func lossRemedy(query, body string) bool {
	if !containsWord(query, []string{"卡", "证件", "凭证", "借阅证", "读者证"}) ||
		!containsWord(query, []string{"丢", "遗失", "找不到", "不见了", "被盗"}) ||
		!containsWord(query, []string{"冒用", "盗用", "挂失", "冻结", "停用"}) {
		return false
	}
	for _, kind := range []string{"银行卡", "信用卡", "社保卡", "身份证", "门禁卡", "公交卡", "校园卡", "医保卡", "手机卡", "借记卡"} {
		if strings.Contains(query, kind) && !strings.Contains(body, kind) {
			return false
		}
	}
	return containsWord(body, []string{"卡", "证件", "凭证", "读者证", "借阅证"}) && containsWord(body, []string{"挂失", "冻结", "停用"}) &&
		containsWord(body, []string{"遗失", "丢失", "被盗", "挂失"})
}

func rankEvidence(query string, docs map[uint]Snapshot, hits []retrieval.Candidate, strategy Strategy, weighted bool) []retrieval.Candidate {
	q := normalizeSearch(query)
	ids := identifiers.FindAllString(q, -1)
	objects := variant.FindAllString(q, -1)
	// A date in a change query is a ranking hint, not an identity constraint.
	change := containsWord(q, []string{"变更", "新旧", "调整", "对比", "比较", "区别", "分别", "延期", "截止", "不同"})
	multi := (strategy.coversFiles() && len(docs) > 1) || change || len(strings.Fields(q)) > 1 || strings.ContainsAny(q, ",、;")
	required := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return change && calendarDate.MatchString(id) })
	type item struct {
		hit       retrieval.Candidate
		exact     bool
		score     float64
		supported bool
	}
	var items []item
	var peak float32
	for _, h := range hits {
		doc := docs[h.DocumentID]
		s, ok := resolve(doc, h)
		if !ok {
			continue
		}
		body := normalizeSearch(s.Heading + " " + s.Text)
		file := normalizeSearch(doc.Document.FileName)
		text := file + " " + body
		if len(objects) > 0 && !containsWord(text, objects) && variant.MatchString(text) {
			continue
		}
		if languageConflict(q, body) || !attributeMatch(q, body) {
			continue
		}
		exact := len(ids) > 0 && slices.ContainsFunc(ids, func(id string) bool { return termCount(text, id, 1) > 0 })
		if len(required) > 0 && !slices.ContainsFunc(required, func(id string) bool { return termCount(text, id, 1) > 0 }) {
			continue
		}
		supported := strategy.coversFiles() && len(docs) > 1 && datedSubject(q, body) || h.VectorRank == 1 && h.VectorScore >= 0.4 && lossRemedy(q, body)
		exact = exact || file != "" && strings.Contains(q, file) || q != "" && termCount(body, q, 1) > 0
		hasVector := h.VectorRank > 0 || h.Supplemental
		peak = max(peak, h.VectorScore)
		// RRF is bounded by two first ranks. A full lexical phrase saturates
		// the lexical component. Missing vector weight is redistributed.
		score := 0.5*(h.RRFScore*61/2) + 0.2*min(1, float64(h.LexicalScore)/30)
		if hasVector {
			score += 0.3 * max(0, min(1, float64(h.VectorScore)))
		} else {
			score /= 0.7
		}
		items = append(items, item{h, exact, score, supported})
	}
	if weighted {
		slices.SortStableFunc(items, func(a, b item) int {
			if a.exact != b.exact {
				if a.exact {
					return -1
				}
				return 1
			}
			return cmp.Compare(b.score, a.score)
		})
	}
	out := make([]retrieval.Candidate, 0, len(items))
	for _, it := range items {
		h := it.hit
		// Compare only against neighbours that passed scope and attribute checks.
		// A subquestion may have low similarity to the whole query.
		if !it.supported && !it.exact && (h.VectorRank > 0 || h.Supplemental) && h.LexicalScore < 10 && !(multi && h.LexicalRank > 0) {
			gap := float32(0.10)
			if weighted && !multi {
				gap = 0.05
			}
			if h.VectorScore < semanticFloor || ((h.LexicalRank == 0 || weighted && !multi) && h.VectorScore < peak-gap) {
				continue
			}
		}
		out = append(out, h)
	}
	return out
}
