package suggest

import "testing"

func TestUserMessageIsJSON(t *testing.T) {
	msg, err := userMessage("{{CONTEXT_JSON}}", []byte(`{"as_of":"2026-10-19T12:00:00Z","items":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if msg[0] != '{' {
		t.Fatalf("user message %s", msg)
	}
	if _, err := userMessage("no placeholder", []byte(`{}`)); err == nil {
		t.Fatal("expected missing placeholder")
	}
}
