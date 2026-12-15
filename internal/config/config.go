// Package config loads config.toml: model choices, budgets, per-source settings and the
// interest profiles that define which fields arXivSignal tracks.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"time"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Models   Models    `toml:"models"`
	Budget   Budget    `toml:"budget"`
	Sources  Sources   `toml:"sources"`
	Profiles []Profile `toml:"profiles"`
}

type Models struct {
	Screen    string `toml:"screen"`
	State     string `toml:"state"`
	Chat      string `toml:"chat"`
	Synthesis string `toml:"synthesis"`
	Embedding string `toml:"embedding"`
}

type Budget struct {
	AnalysisMonthlyUSD float64 `toml:"analysis_monthly_usd"`
	PublicChatDailyUSD float64 `toml:"public_chat_daily_usd"`
}

type Sources struct {
	Arxiv Arxiv `toml:"arxiv"`
	SEC   SEC   `toml:"sec"`
}

type Arxiv struct {
	FeedURL     string   `toml:"feed_url"`
	MinInterval Duration `toml:"min_interval"`
}

type SEC struct {
	MinInterval Duration `toml:"min_interval"`
}

// Profile is one field to track.
type Profile struct {
	ID              string   `toml:"id"`
	Name            string   `toml:"name"`
	Description     string   `toml:"description"`
	ArxivCategories []string `toml:"arxiv_categories"`
	CPCPrefixes     []string `toml:"cpc_prefixes"`
	FormDIndustries []string `toml:"formd_industries"`
	KeywordsAny     []string `toml:"keywords_any"`
	KeywordsNone    []string `toml:"keywords_none"`
}

// Duration parses TOML strings such as "3s" or "150ms".
type Duration struct{ time.Duration }

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

func Parse(b []byte) (*Config, error) {
	var c Config
	md, err := toml.Decode(string(b), &c)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if undec := md.Undecoded(); len(undec) > 0 {
		return nil, fmt.Errorf("config: unknown keys %v", undec)
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return &c, nil
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func (c *Config) validate() error {
	var errs []error
	if len(c.Profiles) == 0 {
		errs = append(errs, errors.New("no profiles"))
	}
	seen := map[string]bool{}
	for i, p := range c.Profiles {
		switch {
		case !idPattern.MatchString(p.ID):
			errs = append(errs, fmt.Errorf("profile %d: id %q must be lowercase letters, digits and hyphens", i, p.ID))
		case seen[p.ID]:
			errs = append(errs, fmt.Errorf("profile %q: duplicate id", p.ID))
		}
		seen[p.ID] = true
		if p.Description == "" {
			errs = append(errs, fmt.Errorf("profile %q: description is required (it drives similarity filtering)", p.ID))
		}
		if len(p.ArxivCategories) == 0 {
			errs = append(errs, fmt.Errorf("profile %q: at least one arxiv category is required", p.ID))
		}
	}
	if c.Budget.AnalysisMonthlyUSD <= 0 || c.Budget.PublicChatDailyUSD <= 0 {
		errs = append(errs, errors.New("budget: both caps must be positive"))
	}
	if c.Sources.Arxiv.MinInterval.Duration < 3*time.Second {
		errs = append(errs, errors.New("sources.arxiv.min_interval: arXiv's terms require at least 3s"))
	}
	if c.Sources.SEC.MinInterval.Duration < 100*time.Millisecond {
		errs = append(errs, errors.New("sources.sec.min_interval: SEC fair access allows at most 10 requests/s (100ms)"))
	}
	return errors.Join(errs...)
}

// ArxivCategories returns the union of every profile's categories, sorted, without duplicates.
func (c *Config) ArxivCategories() []string {
	var out []string
	for _, p := range c.Profiles {
		out = append(out, p.ArxivCategories...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
