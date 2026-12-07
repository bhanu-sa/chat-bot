package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"chat-bot/internal/embed"
	"chat-bot/internal/vector"
)

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

type errorBody struct {
	Error string `json:"error"`
}

type chatBody struct {
	SiteID  string `json:"site_id"`
	Message string `json:"message"`
}

type chatResponse struct {
	Answer  string   `json:"answer"`
	FAQIDs  []string `json:"faq_ids"`
	Matched bool     `json:"matched"`
}

type faqBody struct {
	ID       string `json:"id"`
	SiteID   string `json:"site_id"`
	Category string `json:"category"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	IsActive *bool  `json:"is_active"`
}

type faqResponse struct {
	ID        string    `json:"id"`
	SiteID    string    `json:"site_id"`
	Category  string    `json:"category"`
	Question  string    `json:"question"`
	Answer    string    `json:"answer"`
	IsActive  bool      `json:"is_active"`
	UpdatedAt time.Time `json:"updated_at"`
}

type faqListResponse struct {
	FAQs []faqResponse `json:"faqs"`
}

func (s *Server) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	if err := s.vectors.Ready(ctx); err != nil {
		slog.Error("health", "err", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (s *Server) listFAQs(c *gin.Context) {
	siteID := siteFrom(c)
	faqs, err := s.vectors.List(c.Request.Context(), siteID)
	if err != nil {
		slog.Error("list faqs", "site_id", siteID, "err", err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	out := make([]faqResponse, len(faqs))
	for i, f := range faqs {
		out[i] = toFAQResponse(f)
	}
	c.JSON(http.StatusOK, faqListResponse{FAQs: out})
}

func (s *Server) upsertFAQ(c *gin.Context) {
	siteID := siteFrom(c)
	var body faqBody
	if !bind(c, &body) {
		return
	}
	if body.SiteID != "" && body.SiteID != siteID {
		writeError(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	body.Question = strings.TrimSpace(body.Question)
	body.Answer = strings.TrimSpace(body.Answer)
	body.Category = strings.TrimSpace(body.Category)
	if body.Question == "" || body.Answer == "" {
		writeError(c, http.StatusBadRequest, "question and answer are required")
		return
	}
	if len(body.Question) > maxQuestionLen || len(body.Answer) > maxAnswerLen || len(body.Category) > maxCategoryLen {
		writeError(c, http.StatusBadRequest, "faq text is too long")
		return
	}
	id := strings.ToLower(strings.TrimSpace(body.ID))
	if id == "" {
		var err error
		id, err = newUUID()
		if err != nil {
			slog.Error("faq id", "err", err)
			writeError(c, http.StatusInternalServerError, "internal error")
			return
		}
	} else if !uuidPattern.MatchString(id) {
		writeError(c, http.StatusBadRequest, "id must be a uuid")
		return
	}
	active := true
	if body.IsActive != nil {
		active = *body.IsActive
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()

	if existing, err := s.vectors.Get(ctx, id); err == nil && existing.SiteID != siteID {
		writeError(c, http.StatusUnauthorized, "unauthorized")
		return
	} else if err != nil && !errors.Is(err, vector.ErrNotFound) {
		writeFAQUpstream(c, siteID, id, err)
		return
	}

	faq := vector.FAQ{
		ID:        id,
		SiteID:    siteID,
		Category:  body.Category,
		Question:  body.Question,
		Answer:    body.Answer,
		IsActive:  active,
		UpdatedAt: time.Now().UTC(),
	}
	if err := s.syncPoint(ctx, faq); err != nil {
		writeFAQUpstream(c, siteID, faq.ID, err)
		return
	}
	slog.Info("faq upsert", "site_id", siteID, "faq_id", faq.ID, "active", faq.IsActive)
	c.JSON(http.StatusOK, toFAQResponse(faq))
}

func (s *Server) reindex(c *gin.Context) {
	siteID := siteFrom(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()

	faqs, err := s.vectors.List(ctx, siteID)
	if err != nil {
		writeUpstream(c, siteID, err)
		return
	}
	indexed := 0
	for _, f := range faqs {
		f.UpdatedAt = time.Now().UTC()
		if err := s.syncPoint(ctx, f); err != nil {
			writeUpstream(c, siteID, err)
			return
		}
		indexed++
	}
	slog.Info("reindex", "site_id", siteID, "indexed", indexed)
	c.JSON(http.StatusOK, gin.H{"indexed": indexed})
}

func (s *Server) chat(c *gin.Context) {
	siteID := siteFrom(c)
	var body chatBody
	if !bind(c, &body) {
		return
	}
	body.SiteID = strings.TrimSpace(body.SiteID)
	body.Message = strings.TrimSpace(body.Message)
	if body.SiteID == "" || body.Message == "" {
		writeError(c, http.StatusBadRequest, "site_id and message are required")
		return
	}
	if len(body.Message) > maxMessageLen {
		writeError(c, http.StatusBadRequest, "message is too long")
		return
	}
	if body.SiteID != siteID {
		writeError(c, http.StatusUnauthorized, "unauthorized")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	res, err := s.chatSvc.Answer(ctx, siteID, body.Message)
	if err != nil {
		writeUpstream(c, siteID, err)
		return
	}
	if res.FAQIDs == nil {
		res.FAQIDs = []string{}
	}
	c.JSON(http.StatusOK, chatResponse{
		Answer:  res.Answer,
		FAQIDs:  res.FAQIDs,
		Matched: res.Matched,
	})
}

func (s *Server) syncPoint(ctx context.Context, f vector.FAQ) error {
	vec, err := s.embedder.Embed(ctx, embed.Document(f.Question, f.Answer))
	if err != nil {
		return err
	}
	return s.vectors.Upsert(ctx, vector.Point{
		ID:        f.ID,
		SiteID:    f.SiteID,
		Category:  f.Category,
		Question:  f.Question,
		Answer:    f.Answer,
		IsActive:  f.IsActive,
		UpdatedAt: f.UpdatedAt,
		Vector:    vec,
	})
}

func toFAQResponse(f vector.FAQ) faqResponse {
	return faqResponse{
		ID:        f.ID,
		SiteID:    f.SiteID,
		Category:  f.Category,
		Question:  f.Question,
		Answer:    f.Answer,
		IsActive:  f.IsActive,
		UpdatedAt: f.UpdatedAt,
	}
}

func bind(c *gin.Context, dst any) bool {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeBindError(c, err)
		return false
	}
	if dec.More() {
		writeError(c, http.StatusBadRequest, "invalid json")
		return false
	}
	return true
}

func writeBindError(c *gin.Context, err error) {
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) || strings.Contains(err.Error(), "request body too large") {
		writeError(c, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	writeError(c, http.StatusBadRequest, "invalid json")
}

func writeError(c *gin.Context, status int, msg string) {
	c.JSON(status, errorBody{Error: msg})
}

func writeUpstream(c *gin.Context, siteID string, err error) {
	status, msg := upstreamStatus(err)
	slog.Error("upstream", "site_id", siteID, "err", err)
	writeError(c, status, msg)
}

func writeFAQUpstream(c *gin.Context, siteID, faqID string, err error) {
	status, msg := upstreamStatus(err)
	slog.Error("upstream", "site_id", siteID, "faq_id", faqID, "err", err)
	c.JSON(status, gin.H{"error": msg, "id": faqID})
}

func upstreamStatus(err error) (int, string) {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return http.StatusGatewayTimeout, "upstream timeout"
	}
	if strings.Contains(err.Error(), "gemini status 429") {
		return http.StatusBadGateway, "Gemini free limit reached. Wait a minute, or until tomorrow, and try again."
	}
	if strings.Contains(err.Error(), "credit balance is too low") {
		return http.StatusBadGateway, "Claude rejected the request because this Anthropic account has no API credits. Add credits in Plans & Billing, then try again."
	}
	if strings.Contains(err.Error(), "must be a valid workspace ID") {
		return http.StatusBadGateway, "Claude rejected ANTHROPIC_WORKSPACE_ID. Copy the full id from the console ID column."
	}
	if strings.Contains(err.Error(), "not scoped to a workspace") {
		return http.StatusBadGateway, "Claude needs a workspace id. Add ANTHROPIC_WORKSPACE_ID to .env and restart the server."
	}
	return http.StatusBadGateway, "upstream request failed"
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
