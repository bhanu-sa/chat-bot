package api

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	l := NewLimiter(2, time.Minute)
	if !l.Allow("teacher-app") || !l.Allow("teacher-app") {
		t.Fatal("first requests should pass")
	}
	if l.Allow("teacher-app") {
		t.Fatal("third request should be limited")
	}
	if !l.Allow("other-site") {
		t.Fatal("limit is per site")
	}
}

func TestBearerToken(t *testing.T) {
	if got := bearerToken("Bearer secret-key"); got != "secret-key" {
		t.Fatalf("got %q", got)
	}
	if got := bearerToken("bearer  secret-key"); got != "secret-key" {
		t.Fatalf("got %q", got)
	}
	if bearerToken("secret-key") != "" || bearerToken("") != "" {
		t.Fatal("expected empty token")
	}
}

func TestNewUUID(t *testing.T) {
	id, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	if !uuidPattern.MatchString(id) {
		t.Fatalf("uuid %q", id)
	}
}
