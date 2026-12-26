package config

import (
	"github.com/BurntSushi/toml"
	"testing"
)

func TestV232QueueDefaults(t *testing.T) {
	for _, c := range []struct {
		raw     string
		enabled bool
		retries int
		bad     bool
	}{
		{"", true, 3, false}, {"enabled=false\nmaxRetries=0", false, 0, false}, {"enabled=false\nrequired=true", false, 3, true}, {"prefetchCount=0", true, 3, true},
	} {
		var cfg Config
		m, e := toml.Decode("[rabbitmqConfig]\n"+c.raw, &cfg)
		if e != nil {
			t.Fatal(e)
		}
		if err := cfg.Rabbitmq.defaults(m); (err != nil) != c.bad || cfg.Enabled != c.enabled || cfg.MaxRetries != c.retries {
			t.Fatalf("invalid defaults for %q", c.raw)
		}
	}
}
