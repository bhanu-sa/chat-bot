// Command seed uploads data/faqs.json to a running API. Each article gets a
// stable id from its site, category, and question, so running it again
// updates articles in place instead of adding copies.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type faq struct {
	Category string `json:"category"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

func main() {
	base := strings.TrimRight(env("API_URL", "http://127.0.0.1:8080"), "/")
	siteID := env("SITE_ID", "teacher-app")
	key := os.Getenv("SITE_API_KEY")
	file := env("FAQ_FILE", "data/faqs.json")

	raw, err := os.ReadFile(file)
	if err != nil {
		fail("read %s: %v", file, err)
	}
	var faqs []faq
	if err := json.Unmarshal(raw, &faqs); err != nil {
		fail("parse %s: %v", file, err)
	}

	client := &http.Client{Timeout: 60 * time.Second}
	for i, f := range faqs {
		body, _ := json.Marshal(map[string]any{
			"id":       stableID(siteID, f.Category, f.Question),
			"site_id":  siteID,
			"category": f.Category,
			"question": f.Question,
			"answer":   f.Answer,
		})
		if err := post(client, base+"/v1/faqs", key, body); err != nil {
			fail("article %d (%s): %v", i+1, f.Question, err)
		}
		fmt.Printf("%2d/%d %s\n", i+1, len(faqs), f.Question)
	}
}

func post(c *http.Client, url, key string, body []byte) error {
	var last error
	for attempt := 0; attempt < 4; attempt++ {
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := c.Do(req)
		if err != nil {
			return err
		}
		out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return nil
		}
		last = fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(out)))
		if resp.StatusCode != http.StatusBadGateway && resp.StatusCode != http.StatusTooManyRequests {
			return last
		}
		time.Sleep(3 * time.Second)
	}
	return last
}

func stableID(site, category, question string) string {
	sum := sha256.Sum256([]byte(site + "|" + category + "|" + question))
	b := sum[:16]
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
