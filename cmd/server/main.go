package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"chat-bot/internal/config"
	"chat-bot/internal/embed"
	api "chat-bot/internal/http"
	"chat-bot/internal/llm"
	"chat-bot/internal/vector"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}

	root, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(root, 20*time.Second)
	defer cancel()

	vectors, err := vector.New(cfg.QdrantURL, cfg.QdrantAPIKey, cfg.QdrantCollection, cfg.EmbedDim)
	if err != nil {
		slog.Error("qdrant", "err", err)
		os.Exit(1)
	}
	defer vectors.Close()
	if err := vectors.EnsureCollection(startCtx); err != nil {
		slog.Error("qdrant collection", "err", err)
		os.Exit(1)
	}

	var answerer llm.Answerer
	chatModel := cfg.GeminiChatModel
	if cfg.AnswerProvider == "anthropic" {
		answerer = llm.New(cfg.AnthropicAPIKey, cfg.AnthropicModel, cfg.AnthropicWorkspaceID)
		chatModel = cfg.AnthropicModel
	} else {
		answerer = llm.NewGemini(cfg.GeminiAPIKey, cfg.GeminiChatModel)
	}
	embedder := embed.NewGemini(cfg.GeminiAPIKey, cfg.GeminiEmbedModel, cfg.EmbedDim)

	srv := &http.Server{
		Addr: ":" + cfg.Port,
		Handler: api.New(api.Deps{
			Vectors:  vectors,
			Embedder: embedder,
			LLM:      answerer,
			MinScore: cfg.MinScore,
			Sites:    cfg.Sites,
			Origins:  cfg.AllowedOrigins,
		}).Router(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()
	slog.Info("listening",
		"port", cfg.Port,
		"collection", cfg.QdrantCollection,
		"embed_model", cfg.GeminiEmbedModel,
		"answer_provider", cfg.AnswerProvider,
		"chat_model", chatModel,
	)

	select {
	case <-root.Done():
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer shutdownCancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("shutdown", "err", err)
			os.Exit(1)
		}
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("listen", "err", err)
			os.Exit(1)
		}
	}
}
