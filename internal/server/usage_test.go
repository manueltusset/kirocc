package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/d-kuro/kirocc/internal/auth"
	"github.com/d-kuro/kirocc/internal/kirousage"
)

type stubTokens struct{ creds *auth.Credentials }

func (s stubTokens) GetToken(context.Context) (*auth.Credentials, error) { return s.creds, nil }

type stubUsage struct {
	calls int
	got   kirousage.Request
	err   error
}

func (s *stubUsage) Get(_ context.Context, r kirousage.Request) (kirousage.Usage, error) {
	s.calls++
	s.got = r
	if s.err != nil {
		return kirousage.Usage{}, s.err
	}
	return kirousage.Usage{Used: float64(s.calls)}, nil
}

func TestUsageCache(t *testing.T) {
	now := time.Unix(1000, 0)
	fetcher := &stubUsage{}
	c := &usageCache{
		tokens:         stubTokens{&auth.Credentials{AccessToken: "tok", Region: "us-east-1", ProfileARN: "arn"}},
		client:         fetcher,
		regionOverride: "eu-central-1",
		now:            func() time.Time { return now },
	}

	u, err := c.get(context.Background())
	if err != nil || u.Used != 1 {
		t.Fatalf("first get = %+v, %v", u, err)
	}
	if fetcher.got != (kirousage.Request{Token: "tok", Region: "eu-central-1", ProfileARN: "arn"}) {
		t.Fatalf("request = %+v", fetcher.got)
	}

	now = now.Add(usageTTL - time.Second)
	if u, _ := c.get(context.Background()); u.Used != 1 || fetcher.calls != 1 {
		t.Fatalf("within TTL: used=%v calls=%d, want cached", u.Used, fetcher.calls)
	}

	now = now.Add(2 * time.Second)
	if u, _ := c.get(context.Background()); u.Used != 2 {
		t.Fatalf("after TTL: used=%v, want refetch", u.Used)
	}

	fetcher.err = errors.New("boom")
	now = now.Add(usageTTL)
	if _, err := c.get(context.Background()); err == nil {
		t.Fatal("expected error to propagate")
	}
}
