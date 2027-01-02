package location

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func CityInText(city, text string) bool {
	city = strings.ToLower(strings.Join(strings.Fields(city), " "))
	// Only a registered alias may omit 市. Always check the original text.
	if base, ok := strings.CutSuffix(city, "市"); ok {
		if _, known := cityAliases[base]; known {
			city = base
		}
	}
	if city == "吉林" || city == "海南" || strings.HasSuffix(city, "省") || strings.HasSuffix(city, "自治区") {
		// A bare ambiguous province name does not establish a city.
		return false
	}
	return containsPlace(city, strings.ToLower(strings.Join(strings.Fields(text), " ")))
}

func containsPlace(city, text string) bool {
	if city == "" {
		return false
	}

	first, _ := utf8.DecodeRuneInString(city)
	last, _ := utf8.DecodeLastRuneInString(city)
	for start := 0; start < len(text); {
		index := strings.Index(text[start:], city)
		if index < 0 {
			return false
		}
		index += start
		end := index + len(city)
		before, _ := utf8.DecodeLastRuneInString(text[:index])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if validPlaceBoundary(city, text[:index], text[end:]) && (unicode.Is(unicode.Han, first) || !cityWordCharacter(before)) &&
			(unicode.Is(unicode.Han, last) || !cityWordCharacter(after)) {
			return true
		}
		start = end
	}
	return false
}

func cityWordCharacter(r rune) bool {
	return !unicode.Is(unicode.Han, r) && (unicode.IsLetter(r) || unicode.IsNumber(r))
}
