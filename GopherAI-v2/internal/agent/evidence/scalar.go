package evidence

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Scalar recognizes a complete numeric spelling. Never convert to float64.
var scalarPattern = regexp.MustCompile(`^[+−-]?(?:(?:[0-9]+|[0-9]{1,3}(?:,[0-9]{3})+)(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func Scalar(s string) bool { return scalarPattern.MatchString(strings.TrimSpace(s)) }

// Assignment keeps both sides in the original spelling.
func Assignment(s string) (field, value string) {
	i := strings.IndexAny(s, "=＝:：")
	if i < 0 {
		i = strings.LastIndexAny(s, "为是")
	}
	if i <= 0 {
		return "", ""
	}
	_, w := utf8.DecodeRuneInString(s[i:])
	value = strings.TrimSpace(s[i+w:])
	ch, _ := utf8.DecodeRuneInString(value)
	if !strings.ContainsRune("0123456789+−-.", ch) {
		return "", ""
	}
	return strings.TrimSpace(s[:i]), value
}
