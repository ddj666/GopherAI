package mcp

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

type WeatherClient struct {
	access chan struct{}
	url    string
	client *client.Client
	closed bool
}

func NewWeatherClient() *WeatherClient {
	return &WeatherClient{access: make(chan struct{}, 1)}
}

func (w *WeatherClient) Close() error {
	w.access <- struct{}{}
	defer func() { <-w.access }()
	w.closed = true
	if w.client == nil {
		return nil
	}
	err := w.client.Close()
	w.client = nil
	return err
}

func (w *WeatherClient) FetchWeather(ctx context.Context, city string) (string, error) {
	url := strings.TrimSpace(os.Getenv("MCP_WEATHER_URL"))
	if url == "" {
		url = "http://localhost:8081/mcp"
	}
	select {
	case w.access <- struct{}{}:
		defer func() { <-w.access }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	if w.closed {
		return "", context.Canceled
	}
	weather := w.client
	if weather == nil || w.url != url {
		if weather != nil {
			weather.Close()
			w.client = nil
		}
		httpTransport, err := transport.NewStreamableHTTP(url)
		if err != nil {
			return "", err
		}
		weather = client.NewClient(httpTransport)
		initRequest := mcp.InitializeRequest{}
		initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
		initRequest.Params.ClientInfo = mcp.Implementation{Name: "GopherAI", Version: "2"}
		if _, err := weather.Initialize(ctx, initRequest); err != nil {
			weather.Close()
			return "", err
		}
		w.client = weather
		w.url = url
	}

	result, err := weather.CallTool(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{Name: "get_weather", Arguments: map[string]any{"city": city}},
	})
	if err != nil {
		weather.Close()
		w.client = nil
		return "", err
	}
	if result.IsError {
		return "", fmt.Errorf("weather MCP returned an error")
	}
	var text strings.Builder
	for _, item := range result.Content {
		if content, ok := item.(mcp.TextContent); ok {
			text.WriteString(content.Text)
			text.WriteByte('\n')
		}
	}
	return text.String(), nil
}
