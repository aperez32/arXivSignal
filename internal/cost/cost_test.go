package cost

import (
	"math"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func TestClaudeOpus(t *testing.T) {
	// 10k fresh input, 50k cache read, 2k output on Opus 5.5:
	// 10k*$4 + 50k*$0.20 + 2k*$20 per MTok = 0.04 + 0.01 + 0.04
	usd, ok := Claude("claude-opus-5-5", Usage{Input: 10_000, CacheRead: 50_000, Output: 2_000})
	if !ok || !near(usd, 0.09) {
		t.Fatalf("got %v, %v", usd, ok)
	}
}

func TestHaikuLongPromptTier(t *testing.T) {
	short, _ := Claude("claude-haiku-5-5", Usage{Input: 100_000, Output: 1_000})
	long, _ := Claude("claude-haiku-5-5", Usage{Input: 100_001, Output: 1_000})
	if !near(short, 0.01+0.0005) {
		t.Errorf("short = %v", short)
	}
	if !near(long, 100_001*0.50/1e6+1_000*2.50/1e6) {
		t.Errorf("long = %v", long)
	}
	// Cache reads count toward the threshold too.
	mixed, _ := Claude("claude-haiku-5-5", Usage{Input: 1_000, CacheRead: 120_000})
	if !near(mixed, 1_000*0.50/1e6+120_000*0.05/1e6) {
		t.Errorf("mixed = %v", mixed)
	}
}

func TestUnknownModelIsUnpriced(t *testing.T) {
	l := NewLedger()
	l.RecordClaude("chat", "claude-unknown", Usage{Input: 1})
	l.RecordEmbedding("embed", "cohere.embed-v4:0", 1_000_000)
	usd, unpriced := l.Total()
	if unpriced != 1 || !near(usd, 0.12) {
		t.Fatalf("usd=%v unpriced=%d", usd, unpriced)
	}
}

func TestFromSDKFallsBackToTotalCacheWrites(t *testing.T) {
	u := FromSDK(anthropic.Usage{InputTokens: 5, CacheCreationInputTokens: 40, CacheReadInputTokens: 7, OutputTokens: 3})
	if u.CacheWrite5m != 40 || u.CacheWrite1h != 0 || u.PromptTokens() != 52 {
		t.Fatalf("%+v", u)
	}
	u = FromSDK(anthropic.Usage{CacheCreationInputTokens: 40, CacheCreation: anthropic.CacheCreation{Ephemeral1hInputTokens: 40}})
	if u.CacheWrite5m != 0 || u.CacheWrite1h != 40 {
		t.Fatalf("%+v", u)
	}
}
