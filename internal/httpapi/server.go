package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"tornsuggest/internal/config"
	"tornsuggest/internal/db"
	"tornsuggest/internal/schedule"
	"tornsuggest/internal/suggest"
)

// Server is the loopback API the userscript reads.
type Server struct {
	db          *db.DB
	cfg         config.Config
	log         *slog.Logger
	srv         *http.Server
	buildPrompt func(context.Context) (suggest.Built, error)
}

func New(cfg config.Config, database *db.DB, log *slog.Logger) *Server {
	s := &Server{db: database, cfg: cfg, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /gemini_response.json", s.gemini)
	mux.HandleFunc("GET /market.json", s.market)
	mux.HandleFunc("GET /full-prompt", s.fullPrompt)
	mux.HandleFunc("POST /suggest", s.suggest)
	mux.HandleFunc("POST /cursor-suggestion", s.cursorSuggestion)
	s.srv = &http.Server{
		Addr:              net.JoinHostPort("127.0.0.1", itoa(cfg.Port)),
		Handler:           cors(mux),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	return s
}

// Run serves until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	errc := make(chan error, 1)
	go func() {
		s.log.Info("http", "addr", s.srv.Addr)
		err := s.srv.ListenAndServe()
		if err != nil && err != http.ErrServerClosed {
			errc <- err
			return
		}
		errc <- nil
	}()
	select {
	case <-ctx.Done():
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(shut)
		return nil
	case err := <-errc:
		return err
	}
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) suggest(w http.ResponseWriter, r *http.Request) {
	inserted, err := s.db.InsertSuggest(r.Context())
	if err != nil {
		s.log.Error("suggest enqueue", "err", err)
		http.Error(w, "database", http.StatusInternalServerError)
		return
	}
	if !inserted {
		writeJSON(w, http.StatusConflict, map[string]string{"status": "already_open"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func (s *Server) prompt(ctx context.Context) (suggest.Built, error) {
	if s.buildPrompt != nil {
		return s.buildPrompt(ctx)
	}
	return (&suggest.Builder{DB: s.db, Config: s.cfg}).Build(ctx)
}

func (s *Server) fullPrompt(w http.ResponseWriter, r *http.Request) {
	built, err := s.prompt(r.Context())
	if err != nil {
		s.log.Error("full-prompt", "err", err)
		http.Error(w, "database", http.StatusInternalServerError)
		return
	}
	if len(built.Listed) == 0 {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, fullPromptFile{
		ContextAsOf:    built.Assembled.Payload.AsOf.UTC(),
		System:         built.System,
		Context:        built.Context,
		ResponseSchema: built.Schema,
	})
}

func (s *Server) cursorSuggestion(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	var body suggest.CursorBody
	if err := json.Unmarshal(raw, &body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	run, err := suggest.PrepareCursor(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	now := time.Now().UTC()
	runID, err := s.db.InsertSucceededRun(r.Context(), db.RunRow{
		Started: now, Finished: now, Model: run.Model,
		ContextAsOf: run.ContextAsOf, Status: "succeeded", Context: run.Context,
	}, run.Rows)
	if err != nil {
		s.log.Error("cursor-suggestion", "err", err)
		http.Error(w, "database", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"status": "stored", "run_id": runID, "model": run.Model, "suggestions": len(run.Rows),
	})
}

func (s *Server) gemini(w http.ResponseWriter, r *http.Request) {
	run, ok, err := s.db.LatestGemini(r.Context())
	if err != nil {
		s.log.Error("gemini response", "err", err)
		http.Error(w, "database", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	out := geminiFile{
		ReceivedAt:  run.ReceivedAt.UTC(),
		ContextAsOf: run.ContextAsOf.UTC(),
		Model:       run.Model,
		Suggestions: make([]geminiSuggestion, len(run.Suggestions)),
	}
	for i, row := range run.Suggestions {
		out.Suggestions[i] = geminiSuggestion{
			ItemID: row.ItemID, ItemName: row.Name, PreviousPrice: row.PreviousPrice,
			NewPrice: row.NewPrice, Kind: row.Kind, Reason: row.Reason,
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) market(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.ListItems(r.Context())
	if err != nil {
		s.log.Error("market", "err", err)
		http.Error(w, "database", http.StatusInternalServerError)
		return
	}
	tracked, _ := schedule.Partition(schedule.WindowItems(rows), s.cfg.TrackedItemLimit)
	ids := make([]int64, len(tracked))
	for i, it := range tracked {
		ids[i] = it.ID
	}
	quotes, err := s.db.LatestQuotes(r.Context(), ids)
	if err != nil {
		s.log.Error("market quotes", "err", err)
		http.Error(w, "database", http.StatusInternalServerError)
		return
	}
	byKey := map[quoteKey]db.SnapshotRow{}
	for _, q := range quotes {
		byKey[quoteKey{q.ItemID, q.Source}] = q
	}
	file := marketFile{AsOf: time.Now().UTC(), Items: make([]marketItem, len(tracked))}
	for i, it := range tracked {
		item := marketItem{ItemID: it.ID, Name: it.Name, Category: it.Category}
		if q, ok := byKey[quoteKey{it.ID, db.SourceWeav}]; ok {
			fetched := q.ObservedAt.UTC()
			item.WeavFetched = &fetched
			item.WeavSource = q.SourceAsOf
			item.BazaarBest = q.BestAsk
			item.BazaarQty = q.BestQty
			item.BazaarMedian = q.Median
		}
		if q, ok := byKey[quoteKey{it.ID, db.SourceTorn}]; ok {
			fetched := q.ObservedAt.UTC()
			item.TornFetched = &fetched
			item.TornSource = q.SourceAsOf
			item.MarketBest = q.BestAsk
			item.MarketQty = q.BestQty
		}
		file.Items[i] = item
	}
	writeJSON(w, http.StatusOK, file)
}

type quoteKey struct {
	itemID int64
	source string
}

type fullPromptFile struct {
	ContextAsOf    time.Time       `json:"context_as_of"`
	System         string          `json:"system"`
	Context        json.RawMessage `json:"context"`
	ResponseSchema json.RawMessage `json:"response_schema"`
}

type geminiFile struct {
	ReceivedAt  time.Time          `json:"received_at"`
	ContextAsOf time.Time          `json:"context_as_of"`
	Model       string             `json:"model"`
	Suggestions []geminiSuggestion `json:"suggestions"`
}

type geminiSuggestion struct {
	ItemID        int64  `json:"item_id"`
	ItemName      string `json:"item_name"`
	PreviousPrice int64  `json:"previous_price"`
	NewPrice      *int64 `json:"new_price"`
	Kind          string `json:"kind"`
	Reason        string `json:"reason"`
}

type marketFile struct {
	AsOf  time.Time    `json:"as_of"`
	Items []marketItem `json:"items"`
}

type marketItem struct {
	ItemID       int64      `json:"item_id"`
	Name         string     `json:"name"`
	Category     string     `json:"category"`
	WeavFetched  *time.Time `json:"weav3r_fetched_at"`
	WeavSource   *time.Time `json:"weav3r_source_at"`
	BazaarBest   *int64     `json:"bazaar_best_ask"`
	BazaarQty    *int64     `json:"bazaar_best_qty"`
	BazaarMedian *int64     `json:"bazaar_median"`
	TornFetched  *time.Time `json:"torn_fetched_at"`
	TornSource   *time.Time `json:"torn_source_at"`
	MarketBest   *int64     `json:"market_best_ask"`
	MarketQty    *int64     `json:"market_best_qty"`
}

func localOnly(path string) bool {
	return path == "/full-prompt" || path == "/cursor-suggestion"
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localOnly(r.URL.Path) {
			w.Header().Set("Access-Control-Allow-Origin", "https://www.torn.com")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
