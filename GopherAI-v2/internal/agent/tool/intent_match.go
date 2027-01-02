package tool

import (
	query "GopherAI/internal/domain/directive"
	"regexp"
	"strings"
)

// A question about a file operation is not a directive to run it.
var fileConcept = regexp.MustCompile(`^(?:请问|请解释)?(?:如何|怎么|什么是|为什么)[^《，,。；;！？!?、\n]*?((?:使用|读取|查询)(?:文件|文档)|从文件中?读)[^《，,。；;！？!?、\n]*[？?。]*$`)

func FileConcept(q string) bool { return fileConcept.MatchString(strings.TrimSpace(q)) }

const (
	action    = `(?:调用|查询|查找|查看|查一下|查|检索|搜索|读取|翻看|翻|使用|用|参考|依据|根据|按照|按|从)`
	qualifier = `(?:任何的?|其他的?|其它的?|所有的?|已有的?)?(?:这份|该份|我上传的|上传的|我的|已上传的|已选的?|指定的?|当前的?|之前的?|过去的?|聊天|对话|实时的?|今天的?|现在的?)?`
	target    = `(资料|文档|文件|历史|聊天记录|对话记录|记忆|(?:之前|过去|上次|上轮|以前)的?(?:回答|对话|聊天))`
)

var (

	// Match a negative only immediately before this action. No arbitrary
	// wildcard here: another action or a correction must break the scope.
	negativePrefix = regexp.MustCompile(query.NegativePrefix + "$")
)

func (i *Intent) setTarget(object string, mode IntentMode) {
	switch object {
	case "资料", "文档", "文件":
		i.Document = mode
	case "历史", "聊天记录", "对话记录":
		i.History = mode

	}
}

// ContextPolicy controls prompt inputs for this execution only. A ban on
// searching alone does not erase the conversation already in the window.
type ContextPolicy struct {
	ExcludePriorHistory, ExcludeMemory, ExcludeDocumentEvidence, CurrentOnly bool
}

var identifierTail = regexp.MustCompile(`^[a-zA-Z0-9_]`)
var currentOnly = regexp.MustCompile(`^(?:请|请你|这次|本轮|请帮我)*(?:只|仅)(?:根据|参考|依据|使用|看|用|按照)(?:我)?(?:本次|当前|这次|本轮|这条|这张|本条)(?:的|上传的)?(?:问题|提问|输入|消息|附件|图片|图(?:片|中)?|内容|照片)`)
var usePrefix = regexp.MustCompile(`^(?:请|请你|本轮|这次|仅|只|帮我|再|也|改为|改成|更正为|然后|并|并且)*$`)
var evidenceVerb = regexp.MustCompile(`^(?:使用|用|参考|依据|根据|按照|按|从)`)

func (r *Routing) setDirective(object string, mode IntentMode, verb string, amend bool) {
	hide := mode == Forbidden && evidenceVerb.MatchString(verb)
	switch object {
	case "记忆":
		if mode == Required && !amend && r.Context.ExcludeMemory {
			return
		}
		r.Context.ExcludeMemory = mode == Forbidden
		return
	case "资料", "文档", "文件":
		if mode == Required && !amend && r.Document == Forbidden {
			return
		}
		// An explicit selection followed by "not other documents" keeps
		// the selected request scope. Never widen it to the entire library.
		if mode == Forbidden && r.Document == Required && (strings.Contains(verb, "其他") || strings.Contains(verb, "其它")) {
			return
		}
		if mode == Required || hide {
			r.Context.ExcludeDocumentEvidence = hide
		}
	default:
		if name := r.router.aliases[object]; name != "" {
			if mode == Required && r.router.hints[object] {
				r.ToolContext = true
				return
			}
			r.setTool(name, mode)
			return
		}
		if object != "历史" && object != "聊天记录" && object != "对话记录" && mode != Forbidden {
			return
		}
		if mode == Required && !amend && r.History == Forbidden {
			return
		}
		object = "历史"
		if mode == Required || hide {
			r.Context.ExcludePriorHistory = hide
		}
	}
	r.setTarget(object, mode)
}

func (i *Routing) matchClause(clause string, bansOnly, amend bool) {
	matches := i.router.directive.FindAllStringSubmatchIndex(clause, -1)
	// A lookup whose explicit object is a resource does not also request
	// a live reading just because the search term ends in a tool alias.
	// Coordinated requirements and prohibitions are handled below.
	if !bansOnly && (len(matches) == 0 || !usePrefix.MatchString(clause[:matches[0][0]]) || i.router.aliases[clause[matches[0][2]:matches[0][3]]] != "") {
		i.requests(clause)
	}
	previous := 0
	for _, m := range matches {
		mode := Required
		object := clause[m[2]:m[3]]
		prefix := clause[previous:m[0]]
		verb := clause[m[0]:m[2]]
		if negativePrefix.MatchString(prefix) {
			mode = Forbidden
		} else if bansOnly {
			previous = m[1]
			continue
		} else if strings.HasPrefix(verb, "用") && !usePrefix.MatchString(prefix) {
			// A suffix of 引用、作用 or 费用 is not an instruction.
			continue
		} else if previous == 0 && (object == "文件" || object == "文档") {
			if op := fileConcept.FindStringSubmatchIndex(clause); op != nil && op[2] == m[0] {
				previous = m[1]
				continue
			}
		}
		// A tool name embedded in a longer noun only offers context.
		// Restrictions still apply even when qualified by further text.
		tail := clause[m[1]:]
		if i.router.aliases[object] == object && identifierTail.MatchString(tail) {
			previous = m[1]
			continue
		}
		if mode == Required && i.router.aliases[object] != "" && tail != "" && !i.router.shared.MatchString(tail) {
			i.ToolContext = true
		} else {
			// Only an explicit correction by the user can revise a named ban.
			if name := i.router.aliases[object]; name != "" && mode == Required && !i.Context.CurrentOnly && amend && m[0] == matches[0][0] {
				delete(i.Tools, name)
			}
			i.setDirective(object, mode, verb, amend && m[0] == matches[0][0])
		}
		previous = m[1]
		// A bare coordinated noun shares the action. An explicit second
		// verb starts its own directive, even without a comma.
		rest := clause[previous:]
		for {
			next := i.router.shared.FindStringSubmatch(rest)
			if next == nil {
				break
			}
			rest = rest[len(next[0]):]
			if i.router.aliases[next[1]] == next[1] && identifierTail.MatchString(rest) {
				break
			}
			if mode == Required && i.router.aliases[next[1]] != "" && rest != "" && !i.router.shared.MatchString(rest) {
				i.ToolContext = true
				break
			}
			i.setDirective(next[1], mode, verb, false)
		}
	}
}

// ObservationRequest only strips complete exclusions before a query. Leave
// advice, evidence requirements, quotations and mixed clauses intact.
var excludedLookup = regexp.MustCompile(`^(?:请)?` + query.NegativePrefix + action + qualifier + `(?:资料|文档|文件|历史|聊天记录|对话记录)(?:(?:和|与|及|、)(?:资料|文档|文件|历史|聊天记录|对话记录))*[，,；;。]+`)
var onlyQuery = regexp.MustCompile(`^(请)?(?:只|仅)(查|查询|查一下|告诉我|看看)`)

func ObservationRequest(question string) string {
	q := strings.Join(strings.Fields(question), "")
	for {
		end := excludedLookup.FindStringIndex(q)
		if end == nil {
			break
		}
		q = q[end[1]:]
	}
	return onlyQuery.ReplaceAllString(q, "${1}${2}")
}
