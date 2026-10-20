package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultDatabaseURL = "postgres://tornsuggest:tornsuggest@127.0.0.1:5432/tornsuggest?sslmode=disable"

// Lookback is one history distance, with the JSON key preserved from config.
type Lookback struct {
	Name     string
	Duration time.Duration
}

// Config is the process configuration.
type Config struct {
	DatabaseURL         string
	TornAPIKey          string
	GeminiAPIKey        string
	GeminiModel         string
	PromptsDir          string
	SchedulerTick       time.Duration
	TaskLease           time.Duration
	TaskRetention       time.Duration
	TornRatePerMin      int
	TornHTTPTimeout     time.Duration
	TornCooldown        time.Duration
	BazaarSyncInterval  time.Duration
	TornMarketRefresh   time.Duration
	ItemMarketDepth     int
	WeavRatePerMin      int
	WeavDailyLimit      int
	WeavHTTPTimeout     time.Duration
	WeavCooldown        time.Duration
	WeavRefresh         time.Duration
	BookDepth           int
	TrackedItemLimit    int
	RawRetention        time.Duration
	QuoteRetention      time.Duration
	SuggestionRetention time.Duration
	Freshness           time.Duration
	OutlierPct          float64
	MedianWindow        int
	DepthBands          []int
	ContextMinListings  int
	SuggestInterval     time.Duration
	SuggestTimeout      time.Duration
	ContextMaxAge       time.Duration
	Lookbacks           []Lookback
	HistoryTolerance    time.Duration
	Port                int
}

// Load reads .env without overriding the process environment, then applies defaults.
func Load() (Config, error) {
	file, err := readEnvFile(".env")
	if err != nil {
		return Config{}, err
	}
	get := func(key, def string) string {
		if v, ok := os.LookupEnv(key); ok {
			return v
		}
		if v, ok := file[key]; ok {
			return v
		}
		return def
	}

	var cfg Config
	cfg.DatabaseURL = get("DATABASE_URL", defaultDatabaseURL)
	cfg.TornAPIKey = strings.TrimSpace(get("TORN_API_KEY", ""))
	cfg.GeminiAPIKey = strings.TrimSpace(get("GEMINI_API_KEY", ""))
	cfg.GeminiModel = get("GEMINI_MODEL", "gemini-3.8-flash")
	cfg.PromptsDir = get("PROMPTS_DIR", "prompts")

	if cfg.TornAPIKey == "" {
		return Config{}, fmt.Errorf("TORN_API_KEY is required")
	}
	if cfg.GeminiAPIKey == "" {
		return Config{}, fmt.Errorf("GEMINI_API_KEY is required")
	}

	var errp error
	needDur := func(key, def string) time.Duration {
		d, err := parseDuration(get(key, def))
		if err != nil && errp == nil {
			errp = fmt.Errorf("%s: %w", key, err)
		}
		return d
	}
	needInt := func(key, def string) int {
		n, err := strconv.Atoi(strings.TrimSpace(get(key, def)))
		if err != nil && errp == nil {
			errp = fmt.Errorf("%s: %w", key, err)
		}
		return n
	}

	cfg.SchedulerTick = needDur("SCHEDULER_TICK", "15s")
	cfg.TaskLease = needDur("TASK_LEASE", "4m")
	cfg.TaskRetention = needDur("TASK_RETENTION", "7d")
	cfg.TornRatePerMin = needInt("TORN_RATE_PER_MIN", "30")
	cfg.TornHTTPTimeout = needDur("TORN_HTTP_TIMEOUT", "30s")
	cfg.TornCooldown = needDur("TORN_COOLDOWN_ON_RATE_LIMIT", "1m")
	cfg.BazaarSyncInterval = needDur("BAZAAR_SYNC_INTERVAL", "10m")
	cfg.TornMarketRefresh = needDur("TORN_MARKET_REFRESH_INTERVAL", "1h")
	cfg.ItemMarketDepth = needInt("ITEMMARKET_DEPTH", "100")
	cfg.WeavRatePerMin = needInt("WEAV3R_RATE_PER_MIN", "8")
	cfg.WeavDailyLimit = needInt("WEAV3R_DAILY_LIMIT", "900")
	cfg.WeavHTTPTimeout = needDur("WEAV3R_HTTP_TIMEOUT", "30s")
	cfg.WeavCooldown = needDur("WEAV3R_COOLDOWN_ON_RATE_LIMIT", "1m")
	cfg.WeavRefresh = needDur("WEAV3R_REFRESH_INTERVAL", "1h")
	cfg.BookDepth = needInt("BOOK_DEPTH", "100")
	cfg.TrackedItemLimit = needInt("TRACKED_ITEM_LIMIT", "30")
	cfg.RawRetention = needDur("RAW_RETENTION", "30d")
	cfg.QuoteRetention = needDur("QUOTE_RETENTION", "14d")
	cfg.SuggestionRetention = needDur("SUGGESTION_RETENTION", "30d")
	cfg.Freshness = needDur("FRESHNESS", "4h")
	cfg.MedianWindow = needInt("MEDIAN_WINDOW", "20")
	cfg.ContextMinListings = needInt("CONTEXT_MIN_LISTINGS", "3")
	cfg.SuggestInterval = needDur("SUGGEST_INTERVAL", "1h")
	cfg.SuggestTimeout = needDur("SUGGEST_TIMEOUT", "3m")
	cfg.ContextMaxAge = needDur("CONTEXT_MAX_AGE", "2h")
	cfg.HistoryTolerance = needDur("HISTORY_TOLERANCE", "45m")
	cfg.Port = needInt("LOCAL_API_PORT", "8787")
	if errp != nil {
		return Config{}, errp
	}

	pct, err := strconv.ParseFloat(strings.TrimSpace(get("OUTLIER_PCT", "10")), 64)
	if err != nil {
		return Config{}, fmt.Errorf("OUTLIER_PCT: %w", err)
	}
	cfg.OutlierPct = pct

	bands, err := parseInts(get("DEPTH_BAND_PCTS", "1,3"))
	if err != nil {
		return Config{}, fmt.Errorf("DEPTH_BAND_PCTS: %w", err)
	}
	cfg.DepthBands = bands

	lookbacks, err := parseLookbacks(get("HISTORY_LOOKBACKS", "1h,6h,24h"))
	if err != nil {
		return Config{}, fmt.Errorf("HISTORY_LOOKBACKS: %w", err)
	}
	cfg.Lookbacks = lookbacks

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (cfg Config) validate() error {
	if cfg.TornRatePerMin < 1 || cfg.WeavRatePerMin < 1 {
		return fmt.Errorf("rate per minute must be at least 1")
	}
	if cfg.WeavDailyLimit < 1 {
		return fmt.Errorf("WEAV3R_DAILY_LIMIT must be at least 1")
	}
	if cfg.ItemMarketDepth < 1 || cfg.BookDepth < 1 {
		return fmt.Errorf("book depth must be at least 1")
	}
	if cfg.TrackedItemLimit < 0 {
		return fmt.Errorf("TRACKED_ITEM_LIMIT must be >= 0")
	}
	if cfg.MedianWindow < 1 {
		return fmt.Errorf("MEDIAN_WINDOW must be at least 1")
	}
	if cfg.ContextMinListings < 1 {
		return fmt.Errorf("CONTEXT_MIN_LISTINGS must be at least 1")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("LOCAL_API_PORT must be a port")
	}
	if len(cfg.DepthBands) == 0 {
		return fmt.Errorf("DEPTH_BAND_PCTS must list at least one percent")
	}
	if len(cfg.Lookbacks) == 0 {
		return fmt.Errorf("HISTORY_LOOKBACKS must list at least one duration")
	}
	var longest time.Duration
	for _, lb := range cfg.Lookbacks {
		if lb.Duration > longest {
			longest = lb.Duration
		}
	}
	if cfg.QuoteRetention < longest {
		return fmt.Errorf("QUOTE_RETENTION must cover the longest HISTORY_LOOKBACKS entry")
	}
	if cfg.TaskLease <= cfg.SuggestTimeout {
		return fmt.Errorf("TASK_LEASE must be longer than SUGGEST_TIMEOUT")
	}
	if cfg.SchedulerTick <= 0 || cfg.Freshness <= 0 || cfg.SuggestInterval <= 0 {
		return fmt.Errorf("intervals must be positive")
	}
	return nil
}

func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty duration")
	}
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q", s)
	}
	if d < 0 {
		return 0, fmt.Errorf("invalid duration %q", s)
	}
	return d, nil
}

func parseInts(s string) ([]int, error) {
	parts := splitList(s)
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty list")
	}
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid integer %q", p)
		}
		out = append(out, n)
	}
	return out, nil
}

func parseLookbacks(s string) ([]Lookback, error) {
	parts := splitList(s)
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty list")
	}
	out := make([]Lookback, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		d, err := parseDuration(p)
		if err != nil {
			return nil, err
		}
		if d <= 0 {
			return nil, fmt.Errorf("invalid duration %q", p)
		}
		if seen[p] {
			return nil, fmt.Errorf("duplicate lookback %q", p)
		}
		seen[p] = true
		out = append(out, Lookback{Name: p, Duration: d})
	}
	return out, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func readEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		out[key] = val
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
