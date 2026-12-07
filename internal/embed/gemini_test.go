package embed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeminiEmbed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Errorf("key header missing")
		}
		_, _ = w.Write([]byte(`{"embedding":{"values":[3,4]}}`))
	}))
	defer srv.Close()

	c := NewGemini("test-key", "gemini-embedding-001", 2)
	c.endpoint = srv.URL
	vec, err := c.Embed(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if len(vec) != 2 {
		t.Fatalf("len %d", len(vec))
	}
	// 3-4-5 normalization: 0.6 and 0.8.
	if vec[0] < 0.59 || vec[0] > 0.61 || vec[1] < 0.79 || vec[1] > 0.81 {
		t.Fatalf("normalized = %v", vec)
	}
}
