package location

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func CityInText(city, text string) bool {
	city = strings.ToLower(city)
	if base, ok := strings.CutSuffix(city, "市"); ok && utf8.RuneCountInString(base) >= 2 {
		city = base
	}
	if city == "" {
		return false
	}
	text = strings.ToLower(text)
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
		if (unicode.Is(unicode.Han, first) || !cityWordCharacter(before)) &&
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
