package api

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"chat-bot/internal/config"
	"chat-bot/internal/llm"
	"chat-bot/internal/vector"
)

type Server struct {
	vectors  *vector.Client
	embedder Embedder
	chatSvc  *ChatService
	sites    []config.Site
	origins  map[string]struct{}
	limiter  *Limiter
}

type Deps struct {
	Vectors  *vector.Client
	Embedder Embedder
	LLM      llm.Answerer
	MinScore float64
	Sites    []config.Site
	Origins  []string
}

func New(d Deps) *Server {
	gin.SetMode(gin.ReleaseMode)
	origins := make(map[string]struct{}, len(d.Origins))
	for _, o := range d.Origins {
		origins[o] = struct{}{}
	}
	gen := claudeGenerator{client: d.LLM}
	search := qdrantSearcher{client: d.Vectors}
	return &Server{
		vectors:  d.Vectors,
		embedder: d.Embedder,
		chatSvc:  NewChatService(d.Embedder, search, gen, d.MinScore),
		sites:    d.Sites,
		origins:  origins,
		limiter:  NewLimiter(rateLimit, rateWindow),
	}
}

func (s *Server) Router() http.Handler {
	r := gin.New()
	r.Use(gin.Recovery(), s.requestLog, s.limitBody, s.cors)
	r.GET("/", s.serveUI)
	r.GET("/health", s.health)

	authed := r.Group("/v1", s.siteAuth)
	authed.POST("/faqs", s.upsertFAQ)
	authed.GET("/faqs", s.listFAQs)
	authed.POST("/faqs/reindex", s.reindex)
	authed.POST("/chat", s.chat)
	return r
}

type qdrantSearcher struct {
	client *vector.Client
}

func (q qdrantSearcher) Search(ctx context.Context, siteID string, vec []float32, limit uint64) ([]FAQHit, error) {
	hits, err := q.client.Search(ctx, siteID, vec, limit)
	if err != nil {
		return nil, err
	}
	out := make([]FAQHit, len(hits))
	for i, h := range hits {
		out[i] = FAQHit{
			ID:       h.FAQID,
			Score:    h.Score,
			Category: h.Category,
			Question: h.Question,
			Answer:   h.Answer,
		}
	}
	return out, nil
}

type claudeGenerator struct {
	client llm.Answerer
}

func (g claudeGenerator) Answer(ctx context.Context, question string, faqs []FAQHit) (string, error) {
	snips := make([]llm.Snippet, len(faqs))
	for i, f := range faqs {
		snips[i] = llm.Snippet{
			ID:       f.ID,
			Category: f.Category,
			Question: f.Question,
			Answer:   f.Answer,
		}
	}
	return g.client.Answer(ctx, question, snips)
}
