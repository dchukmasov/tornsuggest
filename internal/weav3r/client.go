package weav3r

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const baseURL = "https://weav3r.dev/api"

// Client fetches one Weav3r bazaar book. It does not apply rate limits.
type Client struct {
	http *http.Client
}

func New(timeout time.Duration) *Client {
	return &Client{http: &http.Client{Timeout: timeout}}
}

// Result is one HTTP attempt.
type Result struct {
	Path         string
	Status       int
	Header       http.Header
	Body         []byte
	RequestedAt  time.Time
	ReceivedAt   time.Time
	NetworkError string
}

// Listing is one ask on a book page.
type Listing struct {
	PlayerID    int64 `json:"player_id"`
	Price       int64 `json:"price"`
	Quantity    int64 `json:"quantity"`
	LastChecked int64 `json:"last_checked"`
}

// Book is one marketplace page.
type Book struct {
	GeneratedAt int64
	HasMore     bool
	Listings    []Listing
}

func (c *Client) Book(ctx context.Context, itemID int64, limit int) (Result, error) {
	if limit < 1 {
		limit = 100
	}
	path := "/marketplace/" + strconv.FormatInt(itemID, 10) + "?limit=" + strconv.Itoa(limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "tornsuggest/1.0")
	requested := time.Now().UTC()
	resp, err := c.http.Do(req)
	if err != nil {
		return Result{Path: path, RequestedAt: requested, NetworkError: err.Error()}, nil
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	received := time.Now().UTC()
	if readErr != nil {
		return Result{
			Path: path, Status: resp.StatusCode, Header: resp.Header.Clone(),
			RequestedAt: requested, ReceivedAt: received, NetworkError: readErr.Error(),
		}, nil
	}
	return Result{
		Path: path, Status: resp.StatusCode, Header: resp.Header.Clone(),
		Body: body, RequestedAt: requested, ReceivedAt: received,
	}, nil
}

// Classify maps the HTTP status. Weav3r rate limits are HTTP 429.
func Classify(status int) (outcome, message string) {
	switch {
	case status == http.StatusTooManyRequests:
		return "rate_limited", "http 429"
	case status >= 400:
		return "http_error", fmt.Sprintf("http %d", status)
	default:
		return "ok", ""
	}
}

// ParseBook reads one marketplace response.
func ParseBook(body []byte) (Book, error) {
	var raw struct {
		GeneratedAt int64     `json:"generated_at"`
		HasMore     bool      `json:"has_more"`
		Listings    []Listing `json:"listings"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Book{}, fmt.Errorf("decode weav3r book: %w", err)
	}
	return Book{GeneratedAt: raw.GeneratedAt, HasMore: raw.HasMore, Listings: raw.Listings}, nil
}

// BodyJSON stores a response body as JSON.
func BodyJSON(body []byte) json.RawMessage {
	if len(body) == 0 {
		return nil
	}
	if json.Valid(body) {
		return json.RawMessage(body)
	}
	wrapped, err := json.Marshal(string(body))
	if err != nil {
		return json.RawMessage(`""`)
	}
	return wrapped
}

// HeaderJSON stores response headers.
func HeaderJSON(h http.Header) json.RawMessage {
	if len(h) == 0 {
		return nil
	}
	b, err := json.Marshal(h)
	if err != nil {
		return nil
	}
	return b
}
