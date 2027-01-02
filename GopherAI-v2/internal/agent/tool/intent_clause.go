package tool

import (
	"GopherAI/internal/domain/directive"
	"regexp"
	"strings"
	"unicode/utf8"
)

var quotedDirective = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~|`[^`\\n]+`|“[^”]*”|「[^」]*」|'[a-zA-Z0-9_]+'|‘[^’]*’|\"[^\"\\n]*\"")

// Mask examples before splitting so their punctuation cannot affect routing.
func DirectiveText(q string) string { return quotedDirective.ReplaceAllString(q, " ") }

var correction = regexp.MustCompile(`^(?:请|但|不过)?(?:改为|改成|更正为)[：:]?`)

type Router struct {
	hints             map[string]bool
	policies          []directive.Policy
	aliases           map[string]string
	directive, shared *regexp.Regexp
}

func NewRouter(policies ...directive.Policy) *Router {
	r := &Router{hints: map[string]bool{}, policies: policies, aliases: make(map[string]string)}
	pattern := target
	for _, p := range policies {
		for _, hint := range p.Hints {
			r.hints[hint] = true
		}
		for _, alias := range append(append([]string{p.Name}, p.Names...), p.Hints...) {
			if alias != "" && r.aliases[alias] == p.Name && alias == p.Name {
				continue
			}
			if alias == "" || p.Name == "" || r.aliases[alias] != "" || regexp.MustCompile("^"+target+"$").MatchString(alias) {
				panic("ambiguous tool directive")
			}
			r.aliases[alias] = p.Name
			pattern = pattern[:len(pattern)-1] + "|" + regexp.QuoteMeta(alias) + ")"
		}
	}
	r.directive = regexp.MustCompile(action + qualifier + pattern)
	r.shared = regexp.MustCompile("^(?:以及|或者|和|与|及|或|、)" + qualifier + pattern)
	// A prefix shared by two adapters must not transfer the longer alias.
	r.directive.Longest()
	r.shared.Longest()
	return r
}

var resources = NewRouter()

func ParseRouting(q string) Routing { return resources.Parse(q) }
func (r *Routing) requests(clause string) {
	for _, p := range r.router.policies {
		if p.Request != nil && p.Request(clause) {
			r.setTool(p.Name, Required)
		}
	}
}

var externalBan = regexp.MustCompile(directive.NegativePrefix + "(?:访问|调用|使用|查询|查|连接)(?:任何|所有|全部)?(?:外部|实时工具|网络服务)|禁止(?:任何|所有|全部)?外部(?:访问|调用|连接)|" + directive.NegativePrefix + "(?:联网|上网)")

// Ignore spacing between a verb and its object, but never join two
// identifier tokens into a different tool name.
func compactDirective(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 1 {
		return fields[0]
	}
	var b strings.Builder
	for i, f := range fields {
		if i > 0 {
			prev := fields[i-1]
			if identifierTail.MatchString(prev[len(prev)-1:]) && identifierTail.MatchString(f) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(f)
	}
	return b.String()
}

func (router *Router) Parse(q string) Routing {
	// Preserve a quoted tool identifier only as the object of a directive.
	text := quotedDirective.ReplaceAllStringFunc(q, func(s string) string {
		_, left := utf8.DecodeRuneInString(s)
		_, right := utf8.DecodeLastRuneInString(s)
		id := strings.TrimSpace(s[left : len(s)-right])
		// A quoted identifier is a single token. A whole quoted instruction
		// or a code fence is still example text.
		if router.aliases[id] != "" {
			return " " + id + " "
		}
		return " "
	})
	r := Routing{Text: text, parsed: true, router: router}
	for _, p := range router.policies {
		if p.NeedsContext != nil && p.NeedsContext(r.Text) {
			r.ToolContext = true
		}
	}
	r.readRequirements()
	for _, part := range strings.FieldsFunc(r.Text, func(c rune) bool {
		return strings.ContainsRune("，,。；;！？!?\n", c)
	}) {
		clause := compactDirective(part)
		if externalBan.MatchString(clause) {
			r.ExternalBan = true
		}
		if currentOnly.MatchString(clause) {
			r.Context = ContextPolicy{CurrentOnly: true, ExcludePriorHistory: true, ExcludeDocumentEvidence: true, ExcludeMemory: true}
			locked := Intent{Document: Forbidden, History: Forbidden, DenyLive: true, ExternalBan: r.ExternalBan}
			for name, mode := range r.Tools {
				if mode == Forbidden {
					locked.setTool(name, Forbidden)
				}
			}
			r.Intent = locked
			r.matchClause(clause, true, false)
		} else if r.Context.CurrentOnly {
			// The other exclusions remain in force after a scoped amendment.
			if loc := correction.FindStringIndex(clause); loc != nil {
				amendment := clause[loc[1]:]
				if match := router.directive.FindStringSubmatchIndex(amendment); match != nil && match[0] == 0 {
					r.matchClause(amendment[:match[1]], false, true)
				} else {
					r.requests(amendment)
				}
			}
			// A later prohibition can cancel an amendment without widening
			// any other part of the current-only context.
			r.matchClause(clause, true, false)
		} else {
			r.matchClause(clause, false, correction.MatchString(clause))
		}
	}
	return r
}
