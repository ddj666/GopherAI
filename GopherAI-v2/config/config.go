package config

import (
	"GopherAI/internal/domain/retrieval"
	"fmt"
	"log"

	"github.com/BurntSushi/toml"
)

type MainConfig struct {
	Port    int    `toml:"port"`
	AppName string `toml:"appName"`
	Host    string `toml:"host"`
}

type MysqlConfig struct {
	MysqlPort         int    `toml:"port"`
	MysqlHost         string `toml:"host"`
	MysqlUser         string `toml:"user"`
	MysqlPassword     string `toml:"password"`
	MysqlDatabaseName string `toml:"databaseName"`
	MysqlCharset      string `toml:"charset"`
}

type JwtConfig struct {
	ExpireDuration int    `toml:"expire_duration"`
	Issuer         string `toml:"issuer"`
	Subject        string `toml:"subject"`
	Key            string `toml:"key"`
}

type Rabbitmq struct {
	Enabled          bool   `toml:"enabled"`
	Required         bool   `toml:"required"`
	PrefetchCount    int    `toml:"prefetchCount"`
	MaxRetries       int    `toml:"maxRetries"`
	RabbitmqPort     int    `toml:"port"`
	RabbitmqHost     string `toml:"host"`
	RabbitmqUsername string `toml:"username"`
	RabbitmqPassword string `toml:"password"`
	RabbitmqVhost    string `toml:"vhost"`
}

type DeepSeekConfig struct {
	APIKey string `toml:"apiKey"`
}

type QdrantConfig struct {
	Host         string `toml:"host"`
	GRPCPort     int    `toml:"grpc_port"`
	Collection   string `toml:"collection"`
	IndexVersion string `toml:"index_version"`
}

type EmbeddingConfig struct {
	Provider  string `toml:"provider"`
	Model     string `toml:"model"`
	Dimension int    `toml:"dimension"`
	BatchSize int    `toml:"batch_size"`
}

type RAGConfig struct {
	LexicalTopK        int             `toml:"lexical_top_k"`
	LexicalPerFile     int             `toml:"lexical_per_file"`
	IndexEnabled       bool            `toml:"index_enabled"`
	Mode               string          `toml:"mode"`
	EmbeddingTimeoutMS int             `toml:"embedding_timeout_ms"`
	Embedding          EmbeddingConfig `toml:"embedding"`
	Qdrant             QdrantConfig    `toml:"qdrant"`
}

type BudgetConfig struct {
	PlannedInputTokens, PlannedOutputTokens int
	ContextTokens                           int
	OutputReserve                           int
	SafetyReserve                           int
	NormalInputTokens                       int
	NormalOutputTokens                      int
	LongOutputTokens                        int
	SummaryOutputTokens                     int
}
type ModelPolicy struct {
	RetryEnabled                                                                                         bool
	MaxAttempts, MaxConcurrency, ImageConcurrency, SummaryConcurrency, RetryBaseDelayMs, RetryMaxDelayMs int
	RetryJitter                                                                                          float64
}
type PrefixCacheConfig struct {
	Enabled, StableTools, StableInstructions, AppendStageContext, StableMemoryOrder, Diagnostics bool
	ObserveUsage                                                                                 *bool
}

func (p PrefixCacheConfig) Observe() bool { return p.ObserveUsage == nil || *p.ObserveUsage }

type AgentConfig struct {
	WeatherDirectReplyEnabled                                                                                    bool
	PrefixCache                                                                                                  PrefixCacheConfig
	Model                                                                                                        ModelPolicy
	PlanningEnabled, ParallelEnabled, DocumentParallelEnabled, ToolRetryEnabled                                  bool
	MaxRounds, MaxExecutions, MaxHistoryExecutions, MaxCallsPerRound, RequestTimeoutSeconds, FinalReserveSeconds int
	Executor                                                                                                     struct{ RequestConcurrency, GlobalConcurrency, WeatherPoolSize, DocumentConcurrency, MaxNormalAttempts, MaxPlannedAttempts int }
	Planner                                                                                                      struct{ MaxTasks, MaxRounds, MaxExecutions, MaxReplans, MaxNoProgressRounds int }
	BudgetEnabled                                                                                                *bool
	Budget                                                                                                       BudgetConfig
}

// AgentSettings also supports offline callers without an initialized configuration.
func AgentSettings() AgentConfig {
	if config == nil {
		return AgentConfig{}
	}
	return config.Agent
}

type ChatConcurrency struct {
	MaxConcurrentTurnsPerUser int `toml:"maxConcurrentTurnsPerUser"`
}

func ChatTurnLimit() int {
	if config == nil || config.ChatConcurrency.MaxConcurrentTurnsPerUser == 0 {
		return 3
	}
	return config.ChatConcurrency.MaxConcurrentTurnsPerUser
}

const ChatModel = "deepseek-flash"

type ModelPrice struct {
	Name    string `toml:"name"`
	Version string `toml:"version"`
	Hit     string `toml:"cache_hit_per_million"`
	Miss    string `toml:"cache_miss_per_million"`
	Output  string `toml:"output_per_million"`
}
type Pricing struct {
	Enabled  bool         `toml:"enabled"`
	Currency string       `toml:"currency"`
	Models   []ModelPrice `toml:"models"`
}

func ModelPricing() Pricing {
	if config == nil {
		return Pricing{}
	}
	return config.LLM.Pricing
}
func IncrementalDelivery() bool {
	return config == nil || config.Stream.Incremental == nil || *config.Stream.Incremental
}

type Config struct {
	LLM struct {
		Pricing Pricing `toml:"pricing"`
	} `toml:"llm"`
	Stream struct {
		Incremental *bool `toml:"incremental_verified_delivery"`
	} `toml:"stream"`
	ChatConcurrency ChatConcurrency `toml:"chatConcurrency"`
	Agent           AgentConfig     `toml:"agent"`
	RAG             RAGConfig       `toml:"rag"`
	MysqlConfig     `toml:"mysqlConfig"`
	JwtConfig       `toml:"jwtConfig"`
	MainConfig      `toml:"mainConfig"`
	Rabbitmq        `toml:"rabbitmqConfig"`
	DeepSeekConfig  `toml:"deepSeekConfig"`
}

var config *Config

// InitConfig 初始化项目配置，把加载错误交回调用方判断。
func InitConfig() error {
	loaded := new(Config)
	meta, err := toml.DecodeFile("config/config.toml", loaded)
	if err != nil {
		return err
	}
	if meta.IsDefined("chatConcurrency", "maxConcurrentTurnsPerUser") && loaded.ChatConcurrency.MaxConcurrentTurnsPerUser < 1 {
		return fmt.Errorf("chatConcurrency.maxConcurrentTurnsPerUser must be positive")
	}
	if err := loaded.Rabbitmq.defaults(meta); err != nil {
		return err
	}
	if err := validateAgent(loaded.Agent, meta); err != nil {
		return err
	}
	config = loaded
	return nil
}

func GetConfig() *Config {
	if config == nil {
		if err := InitConfig(); err != nil {
			log.Fatalf("load config: %v", err)
		}
	}
	return config
}

// HybridLexicalLimits is only for the lexical branch of hybrid retrieval.
func (c RAGConfig) HybridLexicalLimits() retrieval.LexicalLimits {
	limits := retrieval.LexicalLimits{PerFile: c.LexicalPerFile, TopK: c.LexicalTopK}
	if limits.PerFile <= 0 {
		limits.PerFile = 8
	}
	if limits.TopK <= 0 {
		limits.TopK = 20
	}
	return limits
}
