// Package cost prices model calls from their token usage, so every call can be recorded with an
// estimated cost and the budgets (analysis per month, public chat per day) can be enforced.
//
// Prices are list prices in USD per million tokens, checked against
// https://platform.claude.com/docs/en/about-claude/pricing and the AWS Bedrock price list on
// 2026-12-15. A model without a price is reported as unpriced, never guessed.
package cost

import (
	"fmt"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// Price is USD per million tokens.
type Price struct {
	Input, CacheWrite5m, CacheWrite1h, CacheRead, Output float64
}

// Claude prices. Haiku 5.5 has a second tier for prompts over 100k tokens.
var claude = map[string]Price{
	"claude-opus-5-5":   {Input: 4, CacheWrite5m: 5, CacheWrite1h: 8, CacheRead: 0.20, Output: 20},
	"claude-sonnet-5-5": {Input: 2, CacheWrite5m: 2.50, CacheWrite1h: 4, CacheRead: 0.10, Output: 10},
	"claude-haiku-5-5":  {Input: 0.10, CacheWrite5m: 0.125, CacheWrite1h: 0.20, CacheRead: 0.01, Output: 0.50},
}

// Haiku 5.5 above 100k prompt tokens: input and output are documented ($0.50 / $2.50). The cache
// prices here assume the same multipliers as the base tier; verify before relying on them.
var haikuLong = Price{Input: 0.50, CacheWrite5m: 0.625, CacheWrite1h: 1.00, CacheRead: 0.05, Output: 2.50}

const haikuLongThreshold = 100_000

// Bedrock embedding prices, input tokens only.
var embedding = map[string]float64{
	"cohere.embed-v4:0":            0.12,
	"amazon.titan-embed-text-v2:0": 0.02,
}

// Usage is the token breakdown of one Claude call.
type Usage struct {
	Input, CacheWrite5m, CacheWrite1h, CacheRead, Output int64
}

// FromSDK converts the SDK's usage block. Cache writes without a TTL breakdown count as 5-minute.
func FromSDK(u anthropic.Usage) Usage {
	w5, w1 := u.CacheCreation.Ephemeral5mInputTokens, u.CacheCreation.Ephemeral1hInputTokens
	if w5+w1 == 0 && u.CacheCreationInputTokens > 0 {
		w5 = u.CacheCreationInputTokens
	}
	return Usage{Input: u.InputTokens, CacheWrite5m: w5, CacheWrite1h: w1, CacheRead: u.CacheReadInputTokens, Output: u.OutputTokens}
}

// PromptTokens is everything the model read: fresh input plus cache writes and reads.
func (u Usage) PromptTokens() int64 { return u.Input + u.CacheWrite5m + u.CacheWrite1h + u.CacheRead }

// Claude returns the cost of one call, and false if the model has no known price.
func Claude(model string, u Usage) (float64, bool) {
	p, ok := claude[model]
	if !ok {
		return 0, false
	}
	if model == "claude-haiku-5-5" && u.PromptTokens() > haikuLongThreshold {
		p = haikuLong
	}
	usd := float64(u.Input)*p.Input + float64(u.CacheWrite5m)*p.CacheWrite5m +
		float64(u.CacheWrite1h)*p.CacheWrite1h + float64(u.CacheRead)*p.CacheRead + float64(u.Output)*p.Output
	return usd / 1e6, true
}

// Embedding returns the cost of embedding inputTokens with a Bedrock model.
func Embedding(model string, inputTokens int64) (float64, bool) {
	p, ok := embedding[model]
	return float64(inputTokens) * p / 1e6, ok
}

// Entry is one recorded model call.
type Entry struct {
	At       time.Time
	Task     string // e.g. "screen", "state-update", "chat"
	Model    string
	Usage    Usage
	USD      float64
	Unpriced bool
}

// Ledger collects entries for one run. Persistence comes with the store (M1).
type Ledger struct {
	mu      sync.Mutex
	entries []Entry
	now     func() time.Time
}

func NewLedger() *Ledger { return &Ledger{now: time.Now} }

// RecordClaude prices and records a Claude call, returning its cost.
func (l *Ledger) RecordClaude(task, model string, u Usage) float64 {
	usd, ok := Claude(model, u)
	l.add(Entry{At: l.now(), Task: task, Model: model, Usage: u, USD: usd, Unpriced: !ok})
	return usd
}

// RecordEmbedding prices and records an embedding call, returning its cost.
func (l *Ledger) RecordEmbedding(task, model string, inputTokens int64) float64 {
	usd, ok := Embedding(model, inputTokens)
	l.add(Entry{At: l.now(), Task: task, Model: model, Usage: Usage{Input: inputTokens}, USD: usd, Unpriced: !ok})
	return usd
}

func (l *Ledger) add(e Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
}

// Total is the summed cost and the number of unpriced entries.
func (l *Ledger) Total() (usd float64, unpriced int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.entries {
		usd += e.USD
		if e.Unpriced {
			unpriced++
		}
	}
	return usd, unpriced
}

func (l *Ledger) Entries() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Entry(nil), l.entries...)
}

// Format renders a dollar amount with enough precision for sub-cent calls.
func Format(usd float64) string {
	if usd < 0.01 {
		return fmt.Sprintf("$%.5f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}
