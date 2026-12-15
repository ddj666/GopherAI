package weather

import "testing"

func TestWeatherRequestAndCity(t *testing.T) {
	if Requested("根据资料整理当天的出行安排，包括车站和公交。") || !Requested("根据资料确认地点，再告诉我当地是否需要带伞。") {
		t.Fatal("document intent confused with weather")
	}
	for _, raw := range []string{`{"city":"那里"}`, `{"city":"当地"}`, `{"city":"HERE"}`} {
		if _, _, status := ParseArguments(raw); status.Status != "invalid" {
			t.Fatal(raw)
		}
	}
}
