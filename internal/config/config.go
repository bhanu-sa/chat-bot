package config

import (
	"crypto/sha256"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var siteIDPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`)

// Site is one website this process is allowed to serve. The API key is kept only as a hash.
type Site struct {
	ID      string
	KeyHash [32]byte
}

// Config is loaded only from environment variables.
type Config struct {
	Port             string
	QdrantURL        string
	QdrantAPIKey     string
	QdrantCollection string

	GeminiAPIKey     string
	GeminiEmbedModel string
	GeminiChatModel  string
	EmbedDim         int

	AnswerProvider       string
	AnthropicAPIKey      string
	AnthropicModel       string
	AnthropicWorkspaceID string

	MinScore       float64
	Sites          []Site
	AllowedOrigins []string
}

func Load() (Config, error) {
	var cfg Config
	var err error

	cfg.Port = env("PORT", "8080")
	if cfg.QdrantURL, err = required("QDRANT_URL"); err != nil {
		return Config{}, err
	}
	cfg.QdrantAPIKey = strings.TrimSpace(os.Getenv("QDRANT_API_KEY"))
	cfg.QdrantCollection = env("QDRANT_COLLECTION", "faqs")

	if cfg.GeminiAPIKey, err = required("GEMINI_API_KEY"); err != nil {
		return Config{}, err
	}
	cfg.GeminiEmbedModel = env("GEMINI_EMBED_MODEL", "gemini-embedding-001")
	cfg.GeminiChatModel = env("GEMINI_CHAT_MODEL", "gemini-3.5-flash-lite")
	cfg.EmbedDim, err = strconv.Atoi(env("EMBED_DIM", "768"))
	if err != nil || cfg.EmbedDim <= 0 {
		return Config{}, fmt.Errorf("EMBED_DIM must be a positive integer")
	}

	cfg.AnswerProvider = strings.ToLower(env("ANSWER_PROVIDER", "gemini"))
	switch cfg.AnswerProvider {
	case "gemini":
	case "anthropic":
		if cfg.AnthropicAPIKey, err = required("ANTHROPIC_API_KEY"); err != nil {
			return Config{}, err
		}
		if cfg.AnthropicModel, err = required("ANTHROPIC_MODEL"); err != nil {
			return Config{}, err
		}
		cfg.AnthropicWorkspaceID = strings.TrimSpace(os.Getenv("ANTHROPIC_WORKSPACE_ID"))
	default:
		return Config{}, fmt.Errorf("ANSWER_PROVIDER must be gemini or anthropic")
	}

	score, err := strconv.ParseFloat(env("MIN_SCORE", "0.68"), 64)
	if err != nil || score < 0 || score > 1 {
		return Config{}, fmt.Errorf("MIN_SCORE must be between 0 and 1")
	}
	cfg.MinScore = score

	if cfg.Sites, err = parseSites(os.Getenv("SITES")); err != nil {
		return Config{}, err
	}
	cfg.AllowedOrigins = splitCSV(os.Getenv("ALLOWED_ORIGINS"))
	return cfg, nil
}

func parseSites(raw string) ([]Site, error) {
	parts := splitCSV(raw)
	if len(parts) == 0 {
		return nil, fmt.Errorf("SITES is required, for example teacher-app:sk_your_key")
	}
	out := make([]Site, 0, len(parts))
	seenID := make(map[string]struct{}, len(parts))
	seenHash := make(map[[32]byte]struct{}, len(parts))
	for _, part := range parts {
		id, key, ok := strings.Cut(part, ":")
		id = strings.TrimSpace(id)
		key = strings.TrimSpace(key)
		if !ok || !siteIDPattern.MatchString(id) || len(key) < 8 {
			return nil, fmt.Errorf("SITES entries must look like teacher-app:sk_your_key")
		}
		sum := sha256.Sum256([]byte(key))
		if _, dup := seenID[id]; dup {
			return nil, fmt.Errorf("SITES has a duplicate site id")
		}
		if _, dup := seenHash[sum]; dup {
			return nil, fmt.Errorf("SITES has a duplicate API key")
		}
		seenID[id] = struct{}{}
		seenHash[sum] = struct{}{}
		out = append(out, Site{ID: id, KeyHash: sum})
	}
	return out, nil
}

func required(key string) (string, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return v, nil
}

func env(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	return v
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
