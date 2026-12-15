package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestRepoConfigLoads(t *testing.T) {
	c, err := Load("../../config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Profiles) < 1 {
		t.Fatal("expected profiles")
	}
	if c.Sources.Arxiv.MinInterval.Duration != 3*time.Second {
		t.Errorf("arxiv min_interval = %v", c.Sources.Arxiv.MinInterval)
	}
	cats := c.ArxivCategories()
	for i := 1; i < len(cats); i++ {
		if cats[i] <= cats[i-1] {
			t.Fatalf("categories not sorted/unique: %v", cats)
		}
	}
}

func TestValidation(t *testing.T) {
	base, err := os.ReadFile("../../config.toml")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ from, to, want string }{
		"arxiv too fast": {`min_interval = "3s"`, `min_interval = "1s"`, "at least 3s"},
		"bad profile id": {`id          = "robotics"`, `id          = "Robotics!"`, "lowercase"},
		"unknown key":    {"[budget]", "[budget]\nsurprise = 1", "unknown keys"},
		"duplicate id":   {`id          = "robotics"`, `id          = "ai-inference"`, "duplicate"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(string(base), tc.from, tc.to, 1)
			if src == string(base) {
				t.Fatalf("replacement %q not found in config.toml", tc.from)
			}
			_, err := Parse([]byte(src))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}
