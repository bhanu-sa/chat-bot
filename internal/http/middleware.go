package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	maxBodyBytes   = 1 << 20
	rateLimit      = 60
	rateWindow     = time.Minute
	maxMessageLen  = 4000
	maxQuestionLen = 4000
	maxAnswerLen   = 20000
	maxCategoryLen = 200
)

type Limiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*bucket
}

type bucket struct {
	start time.Time
	count int
}

func NewLimiter(limit int, window time.Duration) *Limiter {
	return &Limiter{
		limit:   limit,
		window:  window,
		buckets: make(map[string]*bucket),
	}
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b := l.buckets[key]
	if b == nil || now.Sub(b.start) >= l.window {
		l.buckets[key] = &bucket{start: now, count: 1}
		return true
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}

func (s *Server) limitBody(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	c.Next()
}

func (s *Server) requestLog(c *gin.Context) {
	start := time.Now()
	c.Next()
	slog.Info("http",
		"method", c.Request.Method,
		"path", c.Request.URL.Path,
		"status", c.Writer.Status(),
		"ms", time.Since(start).Milliseconds(),
	)
}

func (s *Server) cors(c *gin.Context) {
	origin := c.GetHeader("Origin")
	if origin != "" {
		if _, ok := s.origins[origin]; ok {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Admin-Key")
			h.Set("Access-Control-Max-Age", "600")
		}
	}
	if c.Request.Method == http.MethodOptions {
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	c.Next()
}

func (s *Server) siteAuth(c *gin.Context) {
	token := bearerToken(c.GetHeader("Authorization"))
	var siteID string
	if token == "" && fromLoopback(c) && len(s.sites) == 1 {
		siteID = s.sites[0].ID
	} else if token != "" {
		sum := sha256.Sum256([]byte(token))
		for i := range s.sites {
			if subtle.ConstantTimeCompare(sum[:], s.sites[i].KeyHash[:]) == 1 {
				siteID = s.sites[i].ID
			}
		}
	}
	if siteID == "" {
		writeError(c, http.StatusUnauthorized, "unauthorized")
		c.Abort()
		return
	}
	if !s.limiter.Allow(siteID) {
		slog.Info("rate limit", "site_id", siteID)
		c.Header("Retry-After", "60")
		writeError(c, http.StatusTooManyRequests, "rate limit exceeded")
		c.Abort()
		return
	}
	c.Set("site_id", siteID)
	c.Next()
}

func siteFrom(c *gin.Context) string {
	id, _ := c.Get("site_id")
	siteID, _ := id.(string)
	return siteID
}

func fromLoopback(c *gin.Context) bool {
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		host = c.Request.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func bearerToken(header string) string {
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}
