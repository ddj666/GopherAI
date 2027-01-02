package config

import (
	"errors"
	"github.com/BurntSushi/toml"
)

func (r *Rabbitmq) defaults(meta toml.MetaData) error {
	if !meta.IsDefined("rabbitmqConfig", "enabled") {
		r.Enabled = true
	}
	if !meta.IsDefined("rabbitmqConfig", "prefetchCount") {
		r.PrefetchCount = 10
	}
	if !meta.IsDefined("rabbitmqConfig", "maxRetries") {
		r.MaxRetries = 3
	}
	if !r.Enabled && r.Required || r.PrefetchCount < 1 || r.PrefetchCount > 100 || r.MaxRetries < 0 || r.MaxRetries > 8 {
		return errors.New("invalid rabbitmqConfig consumer settings")
	}
	return nil
}
