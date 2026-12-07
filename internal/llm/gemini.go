package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const geminiTimeout = 45 * time.Second

// Gemini writes the reply with the same FAQ-only prompt.
type Gemini struct {
	endpoint string
	apiKey   string
	http     *http.Client
}

func NewGemini(apiKey, model string) *Gemini {
	model = strings.Trim(strings.TrimSpace(model), "/")
	return &Gemini{
		endpoint: "https://generativelanguage.googleapis.com/v1beta/models/" + model + ":generateContent",
		apiKey:   strings.TrimSpace(apiKey),
		http: &http.Client{
			Timeout: geminiTimeout + 5*time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Gemini) Answer(ctx context.Context, question string, faqs []Snippet) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, geminiTimeout)
	defer cancel()

	payload, err := json.Marshal(map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": systemPrompt}},
		},
		"contents": []map[string]any{{
			"role": "user",
			"parts": []map[string]string{{
				"text": FormatUserContent(question, faqs),
			}},
		}},
		"generationConfig": map[string]any{"temperature": 0},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("gemini: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("gemini read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemini status %d: %s", resp.StatusCode, clip(body))
	}
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("gemini decode: %w", err)
	}
	if len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini: empty answer")
	}
	return strings.TrimSpace(out.Candidates[0].Content.Parts[0].Text), nil
}
