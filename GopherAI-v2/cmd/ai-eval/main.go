package main

import (
	"GopherAI/evaluation"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
)

func main() {
	suite := flag.String("suite", "all", "all, original, extended, evidence, chat, document, citation, weather, memory, image, rag, rag-original, performance, review")
	output := flag.String("output", "-", "JSON report path or - for stdout")
	baseline := flag.String("baseline", "", "previous report from the same RAG suite")
	repeat := flag.Int("repeat", 1, "measured runs per performance scenario")
	warmup := flag.Int("warmup", 0, "warmup runs per scenario")
	scenario := flag.String("scenario", "", "single performance scenario P01-P10")
	input := flag.String("input", "", "annotated AI JSON report for offline review")
	var database evaluation.Database
	flag.StringVar(&database.Name, "database", "", "dedicated MySQL schema beginning with gopherai_eval_")
	flag.StringVar(&database.Host, "db-host", "", "override MySQL host from config")
	flag.IntVar(&database.Port, "db-port", 0, "override MySQL port from config")
	flag.StringVar(&database.User, "db-user", "", "override MySQL user and read GOPHERAI_EVAL_DB_PASSWORD")
	only := flag.String("case", "", "single question ID within a quality suite")
	flag.Parse()
	if *only != "" && (*suite == "review" || *suite == "performance" || *suite == "rag" || *suite == "rag-original") {
		log.Fatal("--case 仅用于回答质量题集")
	}

	if *suite != "performance" && (*repeat != 1 || *warmup != 0 || *scenario != "") {
		log.Fatal("采样参数仅用于 performance")
	}
	if *suite != "review" && *input != "" {
		log.Fatal("--input 仅用于 review")
	}
	var out io.Writer = os.Stdout
	if *output != "-" {
		file, openErr := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if openErr != nil {
			log.Fatal(openErr)
		}
		defer file.Close()
		out = file
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if *suite == "rag" || *suite == "rag-original" {
		if err := runRAG(encoder, *baseline, *suite == "rag-original"); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *baseline != "" {
		log.Fatal("--baseline 仅适用于 rag 或 rag-original")
	}
	var result evaluation.Report
	var err error
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	switch *suite {
	case "review":
		result, err = evaluation.ScoreReviews(*input)
	case "performance":
		result, err = evaluation.RunPerformance(ctx, database, *warmup, *repeat, *scenario)
	default:
		cases, loadErr := evaluation.Cases(*suite)
		if loadErr != nil {
			log.Fatal(loadErr)
		}
		if *only != "" {
			var selected []evaluation.Case
			for _, test := range cases {
				if test.ID == *only {
					selected = append(selected, test)
				}
			}
			if len(selected) != 1 {
				log.Fatal("题集内找不到唯一题号")
			}
			cases = selected
		}
		result, err = evaluation.Run(ctx, database, cases)
	}
	cancel()
	if err != nil && len(result.Results) == 0 {
		log.Fatal(err)
	}
	if encodeErr := encoder.Encode(result); encodeErr != nil {
		log.Fatal(encodeErr)
	}
	fmt.Fprintf(os.Stderr, "自动检查通过 %d，未通过 %d，运行异常 %d，待人工核对 %d\n", result.Passed, result.Failed, result.Errors, result.ReviewCount)
	if err != nil {
		log.Fatal(err)
	}
}

func runRAG(encoder *json.Encoder, baselinePath string, original bool) error {
	load := evaluation.RunRAG
	if original {
		load = evaluation.RunOriginalRAG
	}
	report, err := load()
	if err != nil {
		return err
	}
	if baselinePath != "" {
		data, err := os.ReadFile(baselinePath)
		if err != nil {
			return err
		}
		var baseline evaluation.RAGReport
		if err := json.Unmarshal(data, &baseline); err != nil {
			return err
		}
		if err := report.Compare(baseline); err != nil {
			return err
		}
	}
	m := report.Metrics
	fmt.Fprintf(os.Stderr, "RAG %d 题 · Recall@5 %.3f · Precision@5 %.3f · MRR %.3f · NDCG@5 %.3f · 无答案 %d/%d\n",
		len(report.Cases), m.Recall, m.Precision, m.MRR, m.NDCG, report.NoAnswer.Passed, report.NoAnswer.Total)
	return encoder.Encode(report)
}
