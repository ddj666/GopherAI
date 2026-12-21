package mcp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestWeatherRetriesAnUpstreamTimeout(t *testing.T) {
	t.Setenv("GOPHERAI_TOOL_RETRY", "1")
	var attempts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"current_condition":[{"temp_C":"24","humidity":"55","windspeedKmph":"10","weatherDesc":[{"value":"Overcast "}],"lang_zh":[{"value":" 阴 "}]}]}`)
	}))
	defer upstream.Close()

	client := WeatherAPIClient{client: &http.Client{Timeout: 250 * time.Millisecond}, baseURL: upstream.URL}
	weather, err := client.GetWeather(t.Context(), "杭州")
	if err != nil || weather.Temperature != 24 || weather.Condition != "阴" || attempts.Load() != 2 {
		t.Fatalf("weather=%+v attempts=%d err=%v", weather, attempts.Load(), err)
	}
}

func TestMissingHumidityIsNotZero(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"current_condition":[{"temp_C":"0","windspeedKmph":"0"}]}`)
	}))
	defer upstream.Close()
	c := WeatherAPIClient{client: upstream.Client(), baseURL: upstream.URL}
	if _, err := c.GetWeather(t.Context(), "杭州"); err == nil {
		t.Fatal("missing humidity reported as zero")
	}
}
