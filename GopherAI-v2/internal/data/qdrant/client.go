package qdrant

import (
	"GopherAI/config"
	"fmt"
	sdk "github.com/qdrant/go-client/qdrant"
	"strings"
)

const Dimensions = 1024

type Client struct {
	db                  *sdk.Client
	collection, version string
}

// New opens the transport only. Setup is an explicit maintenance operation.
func New(c config.QdrantConfig) (*Client, error) {
	if strings.TrimSpace(c.Host) == "" || c.GRPCPort < 1 || c.GRPCPort > 65535 || strings.TrimSpace(c.Collection) == "" || strings.TrimSpace(c.IndexVersion) == "" || len(c.IndexVersion) > 64 {
		return nil, fmt.Errorf("invalid Qdrant endpoint, collection or index version")
	}
	db, err := sdk.NewClient(&sdk.Config{Host: c.Host, Port: c.GRPCPort, SkipCompatibilityCheck: true})
	if err != nil {
		return nil, err
	}
	return &Client{db, c.Collection, c.IndexVersion}, nil
}

func (c *Client) Close() error { return c.db.Close() }
