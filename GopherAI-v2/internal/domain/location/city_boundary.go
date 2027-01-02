package location

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Check the matched occurrence, not the entire sentence. A later explicit
// city can still supply valid evidence after a same-name province.
func validPlaceBoundary(city, before, after string) bool {
	last, _ := utf8.DecodeLastRuneInString(city)
	if !unicode.Is(unicode.Han, last) {
		return true
	}
	if utf8.RuneCountInString(city) < 2 {
		return false
	}
	after = strings.TrimLeftFunc(after, unicode.IsSpace)
	if strings.HasPrefix(after, "特别行政区") && (city == "香港" || city == "澳门") {
		return true
	}
	if strings.HasPrefix(after, "地区") {
		if _, known := cityAliases[city]; known {
			return true
		}
	}
	if strings.HasPrefix(after, "区") && strings.HasSuffix(city, "市") {
		return true
	}
	if strings.HasPrefix(after, "市") {
		_, known := cityAliases[city]
		return known
	}
	for _, suffix := range []string{"省", "自治区", "自治州", "特别行政区", "地区", "区", "县", "旗", "盟"} {
		if strings.HasPrefix(after, suffix) {
			return false
		}
	}
	// Avoid reading a shorter name out of a longer, known city.
	base := strings.TrimSuffix(city, "市")
	for name := range cityAliases {
		if prefix, ok := strings.CutSuffix(name, base); ok && prefix != "" && strings.HasSuffix(before, prefix) {
			return false
		}
	}
	return true
}
