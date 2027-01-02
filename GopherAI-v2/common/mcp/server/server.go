package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

//wttr.in JSON 响应结构

type Description struct {
	Value string `json:"value"`
}

type WttrResponse struct {
	CurrentCondition []struct {
		TempC         string        `json:"temp_C"`
		Humidity      string        `json:"humidity"`
		WindspeedKmph string        `json:"windspeedKmph"`
		WeatherDesc   []Description `json:"weatherDesc"`
		ChineseDesc   []Description `json:"lang_zh"`
	} `json:"current_condition"`

	NearestArea []struct {
		AreaName []struct {
			Value string `json:"value"`
		} `json:"areaName"`
	} `json:"nearest_area"`
}

//统一对外天气结构

type WeatherResponse struct {
	Location    string  `json:"location"`
	Temperature float64 `json:"temperature"`
	Condition   string  `json:"condition"`
	Humidity    int     `json:"humidity"`
	WindSpeed   float64 `json:"windSpeed"`
}

//Weather API Client

type WeatherAPIClient struct {
	client  *http.Client
	baseURL string
}

func NewWeatherAPIClient() *WeatherAPIClient {
	return &WeatherAPIClient{
		client:  &http.Client{Timeout: 4 * time.Second},
		baseURL: "https://wttr.in",
	}
}

func (c *WeatherAPIClient) GetWeather(ctx context.Context, city string) (*WeatherResponse, error) {
	for attempt := 1; ; attempt++ {
		start := time.Now()
		weather, status, err := c.getWeather(ctx, city)
		var networkErr net.Error
		timedOut := errors.As(err, &networkErr) && networkErr.Timeout()
		log.Printf("weather upstream attempt=%d status=%d duration_ms=%d timeout=%t canceled=%t",
			attempt, status, time.Since(start).Milliseconds(), timedOut, ctx.Err() != nil)
		retryable := timedOut || status == http.StatusRequestTimeout || status >= 500
		if err == nil || os.Getenv("GOPHERAI_TOOL_RETRY") != "1" || attempt == 2 || !retryable || ctx.Err() != nil {
			return weather, err
		}
	}
}

func (c *WeatherAPIClient) getWeather(ctx context.Context, city string) (*WeatherResponse, int, error) {
	apiURL := fmt.Sprintf(
		"%s/%s?format=j1&lang=zh",
		c.baseURL, url.PathEscape(city),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create request failed: %w", err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("http request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("weather upstream HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response failed: %w", err)
	}

	var wttrResp WttrResponse
	if err := json.Unmarshal(body, &wttrResp); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("json parse failed: %w", err)
	}

	if len(wttrResp.CurrentCondition) == 0 {
		return nil, resp.StatusCode, fmt.Errorf("no weather data")
	}

	cc := wttrResp.CurrentCondition[0]

	temp, tempErr := strconv.ParseFloat(cc.TempC, 64)
	humidity, humidityErr := strconv.Atoi(cc.Humidity)
	wind, windErr := strconv.ParseFloat(cc.WindspeedKmph, 64)
	if tempErr != nil || math.IsNaN(temp) || math.IsInf(temp, 0) ||
		humidityErr != nil || humidity < 0 || humidity > 100 ||
		windErr != nil || math.IsNaN(wind) || math.IsInf(wind, 0) || wind < 0 {
		return nil, resp.StatusCode, errors.New("invalid weather measurements")
	}

	location := "站点未提供"
	if len(wttrResp.NearestArea) > 0 &&
		len(wttrResp.NearestArea[0].AreaName) > 0 {
		if station := strings.TrimSpace(wttrResp.NearestArea[0].AreaName[0].Value); station != "" {
			location = station
		}
	}

	condition := "未知"
	for _, descriptions := range [][]Description{cc.ChineseDesc, cc.WeatherDesc} {
		if len(descriptions) > 0 && strings.TrimSpace(descriptions[0].Value) != "" {
			condition = strings.TrimSpace(descriptions[0].Value)
			break
		}
	}

	return &WeatherResponse{
		Location:    location,
		Temperature: temp,
		Condition:   condition,
		Humidity:    humidity,
		WindSpeed:   wind,
	}, resp.StatusCode, nil
}

/*
	========================
	MCP Server
	========================
*/

func NewMCPServer() *server.MCPServer {
	weatherClient := NewWeatherAPIClient()

	mcpServer := server.NewMCPServer(
		"weather-query-server",
		"1.0.0",
		server.WithToolCapabilities(true),
		server.WithLogging(),
	)

	mcpServer.AddTool(
		mcp.NewTool(
			"get_weather",
			mcp.WithDescription("获取指定城市的天气信息"),
			mcp.WithString(
				"city",
				mcp.Description("城市名称，如 Beijing、上海"),
				mcp.Required(),
			),
		),
		func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := request.GetArguments()
			city, ok := args["city"].(string)
			if !ok || city == "" {
				return nil, fmt.Errorf("invalid city argument")
			}

			weather, err := weatherClient.GetWeather(ctx, city)
			if err != nil {
				return nil, err
			}

			resultText := fmt.Sprintf(
				"城市: %s\n温度: %.1f°C\n天气: %s\n湿度: %d%%\n风速: %.1f km/h",
				weather.Location,
				weather.Temperature,
				weather.Condition,
				weather.Humidity,
				weather.WindSpeed,
			)

			return &mcp.CallToolResult{
				Content: []mcp.Content{
					mcp.TextContent{
						Type: "text",
						Text: resultText,
					},
				},
			}, nil
		},
	)

	return mcpServer
}

// StartServer 启动MCP服务器
// httpAddr: HTTP服务器监听的地址（例如":8080"）
func StartServer(httpAddr string) error {
	mcpServer := NewMCPServer()

	httpServer := server.NewStreamableHTTPServer(mcpServer)
	log.Printf("HTTP MCP server listening on %s/mcp", httpAddr)
	return httpServer.Start(httpAddr)
}
