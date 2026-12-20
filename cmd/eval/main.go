// Command eval measures how often the chosen model answers as it should, and writes the results
// to docs/evaluation.md, or to the file EVAL_RESULTS names. EVAL_CASES=heldout asks the held-out
// cases instead, whose results go under their own heading. The stub is never scored.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/eval"
	"github.com/cferrante/conversation-handoff/internal/sample"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "make eval:", err)
		os.Exit(1)
	}
}

func run() error {
	c, err := config.Load(config.Eval, os.Args[1:], os.Getenv)
	if err != nil {
		return err
	}
	suite, name := eval.Written(), c.Model.Name
	switch cases := os.Getenv("EVAL_CASES"); cases {
	case "":
	case "heldout":
		suite, name = eval.HeldOut(), name+", held-out"
	default:
		return fmt.Errorf("EVAL_CASES is %s; leave it out for the written cases, or set heldout", cases)
	}
	if !c.Model.IsSet() {
		return errors.New("MODEL_URL and MODEL_NAME are not set; they choose the model to evaluate. The stub is never scored")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// A model that can't be reached has no score. One that is there but answers badly has one.
	fmt.Printf("make eval: checking the model %s, which can take a minute to load\n", c.Model.Name)
	var unusable *ai.UnusableError
	if err := sample.CheckModel(ctx, c.Model); err != nil && !errors.As(err, &unusable) {
		return err
	}
	replier, what, err := app.ChooseAI(c.Model)
	if err != nil {
		return err
	}
	fmt.Printf("make eval: %d cases, %d times each, with %s\n\n", len(suite.Cases), eval.Runs, what)
	results, err := suite.Run(ctx, replier, []string{"agent", "human"}, func(r eval.Result) {
		fmt.Printf("  %d of %d  %-20s %s\n", r.Passed, eval.Runs, r.Case.ID, r.Why)
	})
	if err != nil {
		return fmt.Errorf("%w; the results file is unchanged", err)
	}

	report := eval.Report{Model: name, Date: time.Now(), Results: results,
		Platform: fmt.Sprintf("%s/%s, %d cores", runtime.GOOS, runtime.GOARCH, runtime.NumCPU())}
	path := cmp.Or(os.Getenv("EVAL_RESULTS"), "docs/evaluation.md")
	if err := report.Save(path); err != nil {
		return err
	}
	passed, of := report.Passed()
	bar := "doesn't meet"
	if report.MeetsBar() {
		bar = "meets"
	}
	fmt.Printf("\n%d of %d cases passed: %s %s the bar. Results: %s\n", passed, of, name, bar, path)
	return nil
}
