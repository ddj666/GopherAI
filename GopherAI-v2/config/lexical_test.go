package config

import (
	"testing"

	"github.com/BurntSushi/toml"
)

func TestHybridLexicalLimits(t *testing.T) {
	var c Config
	if _, err := toml.DecodeFile("config.example.toml", &c); err != nil {
		t.Fatal(err)
	}
	limits := c.RAG.HybridLexicalLimits()
	if limits.PerFile != 8 || limits.TopK != 20 || limits != (RAGConfig{}).HybridLexicalLimits() {
		t.Fatal(limits)
	}
	if _, err := toml.Decode("[rag]\nlexical_per_file=4\nlexical_top_k=11", &c); err != nil {
		t.Fatal(err)
	}
	if l := c.RAG.HybridLexicalLimits(); l.PerFile != 4 || l.TopK != 11 {
		t.Fatal(l)
	}
}
