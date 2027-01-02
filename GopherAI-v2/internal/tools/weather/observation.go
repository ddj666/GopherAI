package weather

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

const ObservationFailure = "无法核实天气站点或观测数据。"

// Preserve the exact measurement strings for all renderers after validation.
type Observation struct{ Station, Temperature, Condition, Humidity, WindSpeed string }

var observation = regexp.MustCompile(`^城市: [^\r\n]+\n温度: (-?[0-9]+(?:\.[0-9]+)?°C)\n天气: ([^\r\n\[\]【】]+)\n湿度: ((?:100|[0-9]{1,2})%)\n风速: ([0-9]+(?:\.[0-9]+)? km/h)$`)

// ParseObservation accepts the same five-line MCP contract for all execution modes.
func ParseObservation(city, text string) (Observation, string) {
	text = strings.TrimSpace(text)
	if stationConflict(city, text) {
		return Observation{}, "station_conflict"
	}
	if !StationMatches(city, text) {
		return Observation{}, "station_unverified"
	}
	fields := observation.FindStringSubmatch(text)
	if fields == nil || strings.TrimSpace(fields[2]) == "" || strings.TrimSpace(fields[2]) == "未知" {
		return Observation{}, "invalid_observation"
	}
	for _, v := range []string{strings.TrimSuffix(fields[1], "°C"), strings.TrimSuffix(fields[4], " km/h")} {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return Observation{}, "invalid_observation"
		}
	}
	return Observation{stationName(text), fields[1], fields[2], fields[3], fields[4]}, ""
}
