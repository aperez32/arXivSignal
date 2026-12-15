// Command asig is the local CLI: inspect the configuration, check credentials, and (as later
// milestones land) run pipeline stages and evals.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/aperez32/arXivSignal/internal/claude"
	"github.com/aperez32/arXivSignal/internal/config"
	"github.com/aperez32/arXivSignal/internal/cost"
)

const usage = `asig: arXivSignal command-line tool

Usage:
  asig [-config path] profiles     list the fields being tracked
  asig [-config path] auth-check   one tiny Claude call (~$0.00001) to prove credentials work
`

func main() {
	configPath := flag.String("config", "config.toml", "path to config.toml")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	switch flag.Arg(0) {
	case "profiles":
		for _, p := range cfg.Profiles {
			fmt.Printf("%-16s %s\n%16s arXiv %s\n", p.ID, p.Name, "", strings.Join(p.ArxivCategories, ", "))
		}
		fmt.Printf("\nfeeds to fetch: %s\n", strings.Join(cfg.ArxivCategories(), ", "))
	case "auth-check":
		err = authCheck(ctx, cfg)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func authCheck(ctx context.Context, cfg *config.Config) error {
	client, err := claude.NewClient(ctx)
	if err != nil {
		return err
	}
	model := cfg.Models.Screen
	msg, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        anthropic.Model(model),
		MaxTokens:    16,
		Thinking:     anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}},
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("Reply with the single word OK."))},
	})
	if err != nil {
		return fmt.Errorf("auth-check: %w", err)
	}
	var text string
	for _, b := range msg.Content {
		if b.Type == "text" {
			text += b.Text
		}
	}
	usd, _ := cost.Claude(model, cost.FromSDK(msg.Usage))
	fmt.Printf("ok: %s replied %q (stop: %s, cost %s)\n", msg.Model, strings.TrimSpace(text), msg.StopReason, cost.Format(usd))
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "asig:", err)
	os.Exit(1)
}
