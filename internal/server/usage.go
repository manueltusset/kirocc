package server

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	messagesapp "github.com/d-kuro/kirocc/internal/app/messages"
	"github.com/d-kuro/kirocc/internal/httpx"
	"github.com/d-kuro/kirocc/internal/kirousage"
)

// usageTTL bounds how often GET /kiro/usage reaches the control plane; the
// status line polls it on every render.
const usageTTL = 60 * time.Second

type usageFetcher interface {
	Get(ctx context.Context, r kirousage.Request) (kirousage.Usage, error)
}

type usageCache struct {
	tokens         messagesapp.TokenGetter
	client         usageFetcher
	regionOverride string
	now            func() time.Time

	mu        sync.Mutex
	usage     kirousage.Usage
	fetchedAt time.Time
}

func (c *usageCache) get(ctx context.Context) (kirousage.Usage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fetchedAt.IsZero() && c.now().Sub(c.fetchedAt) < usageTTL {
		return c.usage, nil
	}

	creds, err := c.tokens.GetToken(ctx)
	if err != nil {
		return kirousage.Usage{}, err
	}
	region := creds.Region
	if c.regionOverride != "" {
		region = c.regionOverride
	}
	u, err := c.client.Get(ctx, kirousage.Request{Token: creds.AccessToken, Region: region, ProfileARN: creds.ProfileARN})
	if err != nil {
		return kirousage.Usage{}, err
	}
	c.usage, c.fetchedAt = u, c.now()
	return u, nil
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	u, err := s.usage.get(r.Context())
	if err != nil {
		slog.WarnContext(r.Context(), "usage fetch failed", "err", err)
		httpx.WriteError(w, http.StatusBadGateway, httpx.ErrTypeAPI, "usage unavailable")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}
