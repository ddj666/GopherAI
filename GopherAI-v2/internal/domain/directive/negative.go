// Package directive shares the lexical scope of a negated query action.
package directive

// NegativePrefix ends immediately before a verb. A bare 别 must not
// turn 分别查询 (query separately) into a prohibition.
const NegativePrefix = `(?:不必|不用|不要|不需要|无需|禁止|勿|不|(?:^|[^分区个特类])别)(?:再|去|帮我|给我|替我|主动|额外|继续|尝试|自行|直接|进行|特意|单独|另外)*`
