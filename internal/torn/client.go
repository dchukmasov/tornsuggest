package torn

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const baseURL = "https://api.torn.com/v2"

// Client calls the Torn API. It does not apply rate limits.
type Client struct {
	key  string
	http *http.Client
}

func New(key string, timeout time.Duration) *Client {
	return &Client{
		key:  key,
		http: &http.Client{Timeout: timeout},
	}
}

// Result is one HTTP attempt. A network failure still means the call left the process.
type Result struct {
	Path         string
	Status       int
	Header       http.Header
	Body         []byte
	RequestedAt  time.Time
	ReceivedAt   time.Time
	NetworkError string
}

func (c *Client) Profile(ctx context.Context) (Result, error) {
	return c.get(ctx, "/user/profile", nil)
}

func (c *Client) OwnBazaar(ctx context.Context) (Result, error) {
	return c.get(ctx, "/user", url.Values{"selections": {"bazaar"}})
}

func (c *Client) BazaarSells(ctx context.Context, from *int64) (Result, error) {
	q := url.Values{"log": {"1226"}, "limit": {"100"}}
	if from != nil {
		q.Set("from", strconv.FormatInt(*from, 10))
	}
	return c.get(ctx, "/user/log", q)
}

func (c *Client) ItemMarket(ctx context.Context, itemID int64, limit int) (Result, error) {
	if limit < 1 {
		limit = 100
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	return c.get(ctx, "/market/"+strconv.FormatInt(itemID, 10)+"/itemmarket", q)
}

func (c *Client) get(ctx context.Context, path string, query url.Values) (Result, error) {
	stored := path
	endpoint := baseURL + path
	if len(query) > 0 {
		encoded := query.Encode()
		stored += "?" + encoded
		endpoint += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "ApiKey "+c.key)
	req.Header.Set("Accept", "application/json")
	requested := time.Now().UTC()
	resp, err := c.http.Do(req)
	if err != nil {
		return Result{Path: stored, RequestedAt: requested, NetworkError: err.Error()}, nil
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	received := time.Now().UTC()
	if readErr != nil {
		return Result{
			Path: stored, Status: resp.StatusCode, Header: resp.Header.Clone(),
			RequestedAt: requested, ReceivedAt: received, NetworkError: readErr.Error(),
		}, nil
	}
	return Result{
		Path: stored, Status: resp.StatusCode, Header: resp.Header.Clone(),
		Body: body, RequestedAt: requested, ReceivedAt: received,
	}, nil
}

// Classify maps a Torn response to an api_calls outcome.
// Error code 5 is Torn's rate-limit body and is treated as rate_limited.
func Classify(status int, body []byte) (outcome, message string) {
	code, msg, has := apiError(body)
	if status == http.StatusTooManyRequests || code == 5 {
		if msg == "" {
			msg = fmt.Sprintf("http %d", status)
		}
		return "rate_limited", msg
	}
	if status >= 400 {
		if msg == "" {
			msg = fmt.Sprintf("http %d", status)
		}
		return "http_error", msg
	}
	if has {
		if msg == "" {
			msg = "torn api error"
		}
		return "http_error", msg
	}
	return "ok", ""
}

func apiError(body []byte) (code int, message string, has bool) {
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &env) != nil || len(env.Error) == 0 || string(env.Error) == "null" {
		return 0, "", false
	}
	var obj struct {
		Code  int    `json:"code"`
		Error string `json:"error"`
	}
	if json.Unmarshal(env.Error, &obj) == nil && (obj.Code != 0 || obj.Error != "") {
		if obj.Error != "" {
			return obj.Code, fmt.Sprintf("torn api error %d: %s", obj.Code, obj.Error), true
		}
		return obj.Code, fmt.Sprintf("torn api error %d", obj.Code), true
	}
	var text string
	if json.Unmarshal(env.Error, &text) == nil && text != "" {
		return 0, text, true
	}
	return 0, "", false
}

// BodyJSON stores a response body as JSON, wrapping non-JSON text.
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
