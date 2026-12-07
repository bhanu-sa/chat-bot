package api

import (
	"context"
	"errors"
	"testing"
)

type fakeEmbed struct {
	text  string
	vec   []float32
	err   error
	calls int
}

func (f *fakeEmbed) Embed(_ context.Context, text string) ([]float32, error) {
	f.calls++
	f.text = text
	if f.err != nil {
		return nil, f.err
	}
	return f.vec, nil
}

type fakeSearch struct {
	hits   []FAQHit
	calls  int
	siteID string
	limit  uint64
	err    error
}

func (f *fakeSearch) Search(_ context.Context, siteID string, _ []float32, limit uint64) ([]FAQHit, error) {
	f.calls++
	f.siteID = siteID
	f.limit = limit
	if f.err != nil {
		return nil, f.err
	}
	return f.hits, nil
}

type fakeGen struct {
	calls    int
	question string
	faqs     []FAQHit
	answer   string
}

func (f *fakeGen) Answer(_ context.Context, question string, faqs []FAQHit) (string, error) {
	f.calls++
	f.question = question
	f.faqs = append([]FAQHit(nil), faqs...)
	return f.answer, nil
}

func TestLowQdrantScoreDoesNotCallClaude(t *testing.T) {
	emb := &fakeEmbed{vec: []float32{0.1, 0.2}}
	search := &fakeSearch{hits: []FAQHit{
		{ID: "low-a", Score: 0.1, Category: "Account", Question: "q", Answer: "a"},
		{ID: "low-b", Score: 0.34, Category: "Account", Question: "q2", Answer: "a2"},
	}}
	gen := &fakeGen{answer: "should not be used"}
	svc := NewChatService(emb, search, gen, 0.35)

	res, err := svc.Answer(context.Background(), "teacher-app", "How do I reset my password?")
	if err != nil {
		t.Fatal(err)
	}
	if gen.calls != 0 {
		t.Fatalf("claude calls = %d, want 0", gen.calls)
	}
	if search.calls != 1 || search.siteID != "teacher-app" || search.limit != 5 {
		t.Fatalf("search calls=%d site=%s limit=%d", search.calls, search.siteID, search.limit)
	}
	if emb.text != "How do I reset my password?" {
		t.Fatalf("embedded %q", emb.text)
	}
	if res.Matched {
		t.Fatal("matched = true")
	}
	if res.Answer != UnknownAnswer {
		t.Fatalf("answer = %q", res.Answer)
	}
	if len(res.FAQIDs) != 0 {
		t.Fatalf("faq_ids = %#v", res.FAQIDs)
	}
}

func TestNoHitsDoesNotCallClaude(t *testing.T) {
	gen := &fakeGen{answer: "nope"}
	svc := NewChatService(&fakeEmbed{vec: []float32{1}}, &fakeSearch{}, gen, 0.35)
	res, err := svc.Answer(context.Background(), "teacher-app", "anything")
	if err != nil {
		t.Fatal(err)
	}
	if gen.calls != 0 {
		t.Fatalf("claude calls = %d", gen.calls)
	}
	if res.Matched || res.Answer != UnknownAnswer || len(res.FAQIDs) != 0 {
		t.Fatalf("result = %#v", res)
	}
}

func TestScoreAtThresholdCallsClaudeOnce(t *testing.T) {
	gen := &fakeGen{answer: "Open settings and choose Reset password."}
	hits := []FAQHit{
		{ID: "faq-low", Score: 0.1, Question: "other", Answer: "no"},
		{ID: "faq-ok", Score: float32(0.35), Category: "Account", Question: "How do I reset my password?", Answer: "Open settings."},
	}
	svc := NewChatService(&fakeEmbed{vec: []float32{1}}, &fakeSearch{hits: hits}, gen, 0.35)

	res, err := svc.Answer(context.Background(), "teacher-app", "How do I reset my password?")
	if err != nil {
		t.Fatal(err)
	}
	if gen.calls != 1 {
		t.Fatalf("claude calls = %d, want 1", gen.calls)
	}
	if gen.question != "How do I reset my password?" {
		t.Fatalf("question sent to claude = %q", gen.question)
	}
	if len(gen.faqs) != 1 || gen.faqs[0].ID != "faq-ok" {
		t.Fatalf("faqs sent = %#v", gen.faqs)
	}
	if !res.Matched {
		t.Fatal("matched = false")
	}
	if res.Answer != "Open settings and choose Reset password." {
		t.Fatalf("answer = %q", res.Answer)
	}
	if len(res.FAQIDs) != 1 || res.FAQIDs[0] != "faq-ok" {
		t.Fatalf("faq_ids = %#v", res.FAQIDs)
	}
}

func TestEmbedErrorSkipsClaude(t *testing.T) {
	gen := &fakeGen{}
	search := &fakeSearch{}
	svc := NewChatService(&fakeEmbed{err: errors.New("down")}, search, gen, 0.35)
	_, err := svc.Answer(context.Background(), "teacher-app", "hello")
	if err == nil {
		t.Fatal("expected error")
	}
	if search.calls != 0 || gen.calls != 0 {
		t.Fatalf("search=%d claude=%d", search.calls, gen.calls)
	}
}
