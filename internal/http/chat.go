package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

const (
	// UnknownAnswer is returned when no FAQ clears MIN_SCORE. Claude is not called.
	UnknownAnswer = "I don't have an answer for that in the help articles."
	defaultTopK   = 5
)

// FAQHit is one retrieved FAQ. Score is Qdrant cosine similarity.
type FAQHit struct {
	ID       string
	Score    float32
	Category string
	Question string
	Answer   string
}

type Embedder interface {
	Embed(ctx context.Context, text string) ([]float32, error)
}

type Searcher interface {
	Search(ctx context.Context, siteID string, vector []float32, limit uint64) ([]FAQHit, error)
}

// Generator answers from the current question and the FAQs passed in. It has no history.
type Generator interface {
	Answer(ctx context.Context, question string, faqs []FAQHit) (string, error)
}

type ChatResult struct {
	Answer  string
	FAQIDs  []string
	Matched bool
}

type ChatService struct {
	Embed    Embedder
	Search   Searcher
	Generate Generator
	MinScore float64
	TopK     uint64
}

func NewChatService(embedder Embedder, search Searcher, generate Generator, minScore float64) *ChatService {
	return &ChatService{
		Embed:    embedder,
		Search:   search,
		Generate: generate,
		MinScore: minScore,
		TopK:     defaultTopK,
	}
}

// Answer embeds the message, searches this site, and calls the generator once
// only when the best score is at least MinScore.
func (s *ChatService) Answer(ctx context.Context, siteID, message string) (ChatResult, error) {
	unmatched := ChatResult{Answer: UnknownAnswer, FAQIDs: []string{}, Matched: false}

	embedStart := time.Now()
	vec, err := s.Embed.Embed(ctx, message)
	embedDur := time.Since(embedStart)
	if err != nil {
		slog.Info("chat", "site_id", siteID, "embed_ms", embedDur.Milliseconds(), "err", "embed")
		return ChatResult{}, fmt.Errorf("embed: %w", err)
	}

	limit := s.TopK
	if limit == 0 {
		limit = defaultTopK
	}
	qStart := time.Now()
	hits, err := s.Search.Search(ctx, siteID, vec, limit)
	qDur := time.Since(qStart)
	if err != nil {
		slog.Info("chat",
			"site_id", siteID,
			"embed_ms", embedDur.Milliseconds(),
			"qdrant_ms", qDur.Milliseconds(),
			"err", "qdrant",
		)
		return ChatResult{}, fmt.Errorf("qdrant: %w", err)
	}

	var best float32
	if len(hits) > 0 {
		best = hits[0].Score
		for _, h := range hits[1:] {
			if h.Score > best {
				best = h.Score
			}
		}
	}

	kept := make([]FAQHit, 0, len(hits))
	for _, h := range hits {
		if h.Score >= float32(s.MinScore) {
			kept = append(kept, h)
		}
	}

	var claudeDur time.Duration
	result := unmatched
	if len(kept) > 0 {
		cStart := time.Now()
		answer, genErr := s.Generate.Answer(ctx, message, kept)
		claudeDur = time.Since(cStart)
		if genErr != nil {
			slog.Info("chat",
				"site_id", siteID,
				"embed_ms", embedDur.Milliseconds(),
				"qdrant_ms", qDur.Milliseconds(),
				"claude_ms", claudeDur.Milliseconds(),
				"best_score", best,
				"err", "claude",
			)
			return ChatResult{}, fmt.Errorf("claude: %w", genErr)
		}
		ids := make([]string, len(kept))
		for i, h := range kept {
			ids[i] = h.ID
		}
		result = ChatResult{Answer: strings.TrimSpace(answer), FAQIDs: ids, Matched: true}
		if result.Answer == "" {
			return ChatResult{}, fmt.Errorf("claude: empty answer")
		}
	}

	slog.Info("chat",
		"site_id", siteID,
		"embed_ms", embedDur.Milliseconds(),
		"qdrant_ms", qDur.Milliseconds(),
		"claude_ms", claudeDur.Milliseconds(),
		"matched", result.Matched,
		"best_score", best,
		"faq_count", len(result.FAQIDs),
	)
	return result, nil
}
