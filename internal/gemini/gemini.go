package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"google.golang.org/genai"
)

// ModelRow is one object from the model, before filtering.
type ModelRow struct {
	Action   string
	ItemID   int64
	NewPrice int64
	Reason   string
}

// Client calls Gemini with the response schema.
type Client struct {
	model string
	gen   *genai.Client
}

func New(ctx context.Context, apiKey, model string) (*Client, error) {
	gen, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("gemini client: %w", err)
	}
	return &Client{model: model, gen: gen}, nil
}

// Suggest sends one user message and returns the raw suggestion rows.
func (c *Client) Suggest(ctx context.Context, system, user string, schema json.RawMessage) ([]ModelRow, error) {
	schemaObj, err := schemaForAPI(schema)
	if err != nil {
		return nil, err
	}
	result, err := c.gen.Models.GenerateContent(ctx, c.model, genai.Text(user), &genai.GenerateContentConfig{
		SystemInstruction:  &genai.Content{Parts: []*genai.Part{{Text: system}}},
		ResponseMIMEType:   "application/json",
		ResponseJsonSchema: schemaObj,
	})
	if err != nil {
		return nil, fmt.Errorf("gemini generate: %w", err)
	}
	raw := strings.TrimSpace(result.Text())
	if raw == "" {
		return nil, fmt.Errorf("gemini returned empty text")
	}
	return Parse(raw)
}

// Parse reads a suggestions JSON object into model rows.
func Parse(raw string) ([]ModelRow, error) {
	var body struct {
		Suggestions []struct {
			Action   string  `json:"action"`
			ItemID   flexInt `json:"item_id"`
			NewPrice flexInt `json:"new_price"`
			Reason   string  `json:"reason"`
		} `json:"suggestions"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return nil, fmt.Errorf("parse suggestions: %w", err)
	}
	out := make([]ModelRow, 0, len(body.Suggestions))
	for _, row := range body.Suggestions {
		out = append(out, ModelRow{
			Action: row.Action, ItemID: row.ItemID.N, NewPrice: row.NewPrice.N, Reason: row.Reason,
		})
	}
	return out, nil
}

func schemaForAPI(raw json.RawMessage) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("response schema: %w", err)
	}
	delete(m, "$schema")
	sanitize(m)
	return m, nil
}

func sanitize(v any) {
	switch t := v.(type) {
	case map[string]any:
		delete(t, "allOf")
		delete(t, "if")
		delete(t, "then")
		delete(t, "else")
		delete(t, "$schema")
		for _, child := range t {
			sanitize(child)
		}
	case []any:
		for _, child := range t {
			sanitize(child)
		}
	}
}

type flexInt struct {
	N int64
}

func (f *flexInt) UnmarshalJSON(b []byte) error {
	if string(b) == "null" || len(b) == 0 {
		return nil
	}
	var n int64
	if err := json.Unmarshal(b, &n); err == nil {
		f.N = n
		return nil
	}
	var fl float64
	if err := json.Unmarshal(b, &fl); err != nil {
		return err
	}
	if fl == math.Trunc(fl) {
		f.N = int64(fl)
	}
	return nil
}
