package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	"GopherAI/common/mysql"
	"GopherAI/config"
	"GopherAI/internal/app"
	"GopherAI/internal/application/indexing"
	store "GopherAI/internal/data/mysql"
	"GopherAI/internal/data/qdrant"
	"GopherAI/model"
)

type options struct {
	check, apply, verify, retry, reconcile, repair bool
	user                                           int64
}

func (o options) validate() error {
	count := 0
	for _, v := range []bool{o.check, o.apply, o.verify, o.retry, o.reconcile} {
		if v {
			count++
		}
	}
	if count != 1 || o.repair && !o.reconcile || o.user < 0 || (o.apply || o.retry || o.repair) && o.user == 0 {
		return errors.New("choose one operation; writes require --user-id and --repair requires --reconcile")
	}
	return nil
}

func main() {
	var o options
	flag.BoolVar(&o.check, "check", false, "inspect document metadata")
	flag.BoolVar(&o.apply, "apply", false, "enqueue missing documents")
	flag.BoolVar(&o.verify, "verify", false, "verify all active revisions")
	flag.BoolVar(&o.retry, "retry-failed", false, "reset failed jobs")
	flag.BoolVar(&o.reconcile, "reconcile", false, "compare MySQL and Qdrant")
	flag.BoolVar(&o.repair, "repair", false, "schedule reconciliation repairs")
	flag.Int64Var(&o.user, "user-id", 0, "limit maintenance to one account")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected positional arguments")
	}
	if err := run(o); err != nil {
		log.Fatal(err)
	}
}

func run(o options) error {
	if err := o.validate(); err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	cfg := config.GetConfig().RAG
	spec, err := app.VectorSpec(cfg)
	if err != nil {
		return err
	}
	db, err := mysql.Open()
	if err != nil {
		return err
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := store.NewVectorStore(db, spec)
	w := indexing.Worker{Store: repo, Spec: spec}
	if o.verify || o.reconcile {
		client, err := qdrant.New(cfg.Qdrant)
		if err != nil {
			return err
		}
		defer client.Close()
		w.Vectors = client
	}
	if !db.Migrator().HasTable(&model.DocumentVectorIndex{}) || !db.Migrator().HasTable(&model.DocumentVectorJob{}) {
		return errors.New("start the upgraded service to migrate vector tables first")
	}
	issues := 0
	for after := uint(0); ; {
		docs, err := repo.Inventory(ctx, o.user, after)
		if err != nil {
			return err
		}
		if len(docs) == 0 {
			break
		}
		for _, doc := range docs {
			after = doc.ID
			if o.retry {
				if err := repo.Retry(ctx, doc.UserID, doc.ID); err != nil {
					return err
				}
				continue
			}
			if doc.DeletedAt.Valid {
				continue
			}
			n, err := repo.SectionCount(ctx, doc.ID)
			if err != nil {
				return err
			}
			x, err := repo.Index(ctx, doc.UserID, doc.ID)
			if err != nil {
				return err
			}
			status := x.Status
			switch {
			case x.ID == 0:
				status = "missing"
				issues++
				if o.apply || o.repair {
					if err := repo.Schedule(ctx, doc.UserID, doc.ID, 0); err != nil {
						return err
					}
				}
			case x.Status != "ready":
				issues++
			case o.verify || o.reconcile:
				check, cancel := context.WithTimeout(ctx, 30*time.Second)
				err = w.Verify(check, x)
				cancel()
				if err != nil {
					if !errors.Is(err, indexing.ErrMismatch) && !errors.Is(err, qdrant.ErrInvalidPoint) {
						return err
					}
					status = "mismatch"
					issues++
					if o.repair {
						if err := repo.Schedule(ctx, doc.UserID, doc.ID, x.Generation); err != nil {
							return err
						}
					}
				}
			}
			fmt.Printf("document=%d sections=%d indexed=%d generation=%d version=%s status=%s\n", doc.ID, n, x.IndexedSections, x.Generation, spec.Version, status)
		}
	}
	if o.reconcile || o.verify {
		n, err := w.Orphans(ctx, o.user, o.repair)
		if err != nil {
			return err
		}
		fmt.Printf("orphan_revisions=%d\n", n)
		issues += n
	}
	fmt.Printf("issues=%d\n", issues)
	if o.verify && issues > 0 {
		return errors.New("verification failed")
	}
	return nil
}
