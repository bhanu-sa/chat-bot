package config

import "testing"

func setBase(t *testing.T) {
	t.Helper()
	t.Setenv("QDRANT_URL", "http://127.0.0.1:6334")
	t.Setenv("GEMINI_API_KEY", "gem-test")
	t.Setenv("SITES", "teacher-app:sk_test_key")
	t.Setenv("ANSWER_PROVIDER", "")
	t.Setenv("EMBED_DIM", "")
	t.Setenv("MIN_SCORE", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("ANTHROPIC_MODEL", "")
}

func TestLoadDefaults(t *testing.T) {
	setBase(t)
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:3000, https://app.example")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8080" || cfg.QdrantCollection != "faqs" {
		t.Fatalf("port %q collection %q", cfg.Port, cfg.QdrantCollection)
	}
	if cfg.GeminiEmbedModel != "gemini-embedding-001" || cfg.EmbedDim != 768 {
		t.Fatalf("embed %s dim %d", cfg.GeminiEmbedModel, cfg.EmbedDim)
	}
	if cfg.AnswerProvider != "gemini" || cfg.MinScore != 0.68 {
		t.Fatalf("provider %s min %v", cfg.AnswerProvider, cfg.MinScore)
	}
	if len(cfg.Sites) != 1 || cfg.Sites[0].ID != "teacher-app" {
		t.Fatalf("sites = %+v", cfg.Sites)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[1] != "https://app.example" {
		t.Fatalf("origins = %#v", cfg.AllowedOrigins)
	}
}

func TestAnthropicNeedsItsKeys(t *testing.T) {
	setBase(t)
	t.Setenv("ANSWER_PROVIDER", "anthropic")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing ANTHROPIC_API_KEY to fail")
	}
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("ANTHROPIC_MODEL", "m")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRequiresSecrets(t *testing.T) {
	setBase(t)
	t.Setenv("GEMINI_API_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing GEMINI_API_KEY to fail")
	}
	setBase(t)
	t.Setenv("SITES", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing SITES to fail")
	}
}

func TestParseSitesRejectsBadEntry(t *testing.T) {
	if _, err := parseSites("Teacher-App:sk_test_key"); err == nil {
		t.Fatal("expected invalid site id to fail")
	}
	if _, err := parseSites("teacher-app:short"); err == nil {
		t.Fatal("expected short key to fail")
	}
}
