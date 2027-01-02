package mcp

import (
	"GopherAI/config"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

type WeatherClient struct {
	pool chan *weatherConn
	done chan struct{}
	once sync.Once
}

func NewWeatherClient() *WeatherClient {
	n := config.AgentSettings().Executor.WeatherPoolSize
	if n <= 0 {
		n = 3
	}
	n = min(n, 32)
	w := &WeatherClient{pool: make(chan *weatherConn, n), done: make(chan struct{})}
	for range n {
		w.pool <- &weatherConn{access: make(chan struct{}, 1)}
	}
	return w
}
func (w *WeatherClient) Close() error {
	var err error
	w.once.Do(func() {
		close(w.done)
		for i := 0; i < cap(w.pool); i++ {
			if e := (<-w.pool).Close(); e != nil {
				err = e
			}
		}
	})
	return err
}
func (w *WeatherClient) FetchWeather(ctx context.Context, city string) (string, error) {
	select {
	case <-w.done:
		return "", context.Canceled
	case <-ctx.Done():
		return "", ctx.Err()
	case conn := <-w.pool:
		defer func() { w.pool <- conn }()
		select {
		case <-w.done:
			return "", context.Canceled
		default:
			return conn.FetchWeather(ctx, city)
		}
	}
}

type weatherConn struct {
	access chan struct{}
	url    string
	client *client.Client
	closed bool
}

func (w *weatherConn) Close() error {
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

func (w *weatherConn) FetchWeather(ctx context.Context, city string) (string, error) {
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
