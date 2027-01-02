package app

import (
	"GopherAI/common/mysql"
	"GopherAI/config"
	store "GopherAI/internal/data/mysql"
	"context"
	"errors"
	"log"
	"time"
)

// RecoverLegacy is an explicit offline command. Normal processes never take
// ownership of turns written by a pre-lease binary.
func RecoverLegacy(ctx context.Context) (err error) {
	if err = config.InitConfig(); err != nil {
		return err
	}
	db, err := mysql.OpenMigrated()
	if db != nil {
		defer func() { err = errors.Join(err, closeDatabase(db)) }()
	}
	if err != nil {
		return err
	}
	for {
		n, e := store.NewChatStore(db).RecoverTurns(ctx, true)
		if e != nil {
			return e
		}
		log.Printf("legacy turns recovered=%d", n)
		if n < 50 {
			return nil
		}
	}
}

type turnRecovery interface {
	RecoverTurns(context.Context, bool) (int, error)
}
type releasedDocuments interface{ PurgeAfterRestart(context.Context) error }

func startRecovery(parent context.Context, s turnRecovery, d releasedDocuments) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticks := time.NewTicker(10 * time.Second)
		defer ticks.Stop()
		for i := 0; ; i++ {
			batch, finish := context.WithTimeout(ctx, 8*time.Second)
			n, err := s.RecoverTurns(batch, false)
			finish()
			if err != nil && ctx.Err() == nil {
				log.Print("turn recovery incomplete")
			}
			if n > 0 {
				log.Printf("turn_recovered count=%d", n)
			}
			if i%6 == 0 || n > 0 {
				purge, end := context.WithTimeout(ctx, 5*time.Second)
				if err := d.PurgeAfterRestart(purge); err != nil && ctx.Err() == nil {
					log.Print("document cleanup deferred")
				}
				end()
			}
			select {
			case <-ctx.Done():
				return
			case <-ticks.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
