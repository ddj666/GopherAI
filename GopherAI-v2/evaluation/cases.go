package evaluation

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
)

//go:embed cases/*.json evidence.json fixtures/*.md fixtures/*.txt rag_cases.json rag_extended.json rag_dev.json rag_test.json
var dataset embed.FS

type Case struct {
	Agent     *AgentSpec        `json:"agent,omitempty"`
	Evidence  map[string]string `json:"evidence,omitempty"`
	Forbidden []string          `json:"forbidden,omitempty"`
	Sentences int               `json:"sentences,omitempty"`
	ID        string            `json:"id"`
	Suite     string            `json:"suite"`
	Question  string            `json:"question"`
	Documents []string          `json:"documents,omitempty"`
	Facts     [][]string        `json:"facts"`
	Tools     []string          `json:"tools,omitempty"`
	Sources   []string          `json:"sources,omitempty"`
	Review    string            `json:"review,omitempty"`
	City      string            `json:"city,omitempty"`
	Setup     string            `json:"setup,omitempty"`
	Stream    bool              `json:"stream,omitempty"`
	Scope     bool              `json:"scope,omitempty"`
}

func Cases(suite string) ([]Case, error) {
	if suite == "agent" {
		return agentCases()
	}
	paths, err := fs.Glob(dataset, "cases/*.json")
	if err != nil {
		return nil, err
	}
	if suite == "evidence" {
		paths = []string{"evidence.json"}
	}
	var result []Case
	for _, path := range paths {
		data, err := dataset.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var cases []Case
		if err := json.Unmarshal(data, &cases); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, test := range cases {
			if suite == "all" || suite == test.Suite || (suite == "original" && test.Suite != "extended") {
				result = append(result, test)
			}
		}
	}
	if len(result) == 0 {
		return nil, errors.New("未知的验收范围")
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}
