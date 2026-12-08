// Package kirousage fetches the account's credit usage via GetUsageLimits on
// the Kiro control plane (management.<region>.kiro.dev).
package kirousage

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	amzTarget     = "AmazonCodeWhispererService.GetUsageLimits"
	origin        = "KIRO_CLI"
	resourceType  = "AGENTIC_REQUEST"
	creditType    = "CREDIT"
	errBodyLimit  = 2048
	respBodyLimit = 1 << 20
)

// Usage is the credit breakdown of the current billing period.
type Usage struct {
	Plan       string  `json:"plan,omitempty"`
	Used       float64 `json:"used"`
	Limit      float64 `json:"limit"`
	Overage    float64 `json:"overage"`
	OverageCap float64 `json:"overage_cap"`
	OverageUSD float64 `json:"overage_usd"`
	OverageOn  bool    `json:"overage_enabled"`
	ResetsAt   int64   `json:"resets_at,omitzero"`
	Currency   string  `json:"currency,omitempty"`
}

// Request carries the credential and routing inputs for a usage fetch.
type Request struct {
	Token      string
	Region     string
	ProfileARN string
}

// Client fetches usage limits.
type Client struct {
	httpClient *http.Client
	baseURL    string
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL sets a custom endpoint (for testing).
func WithBaseURL(url string) Option {
	return func(c *Client) { c.baseURL = url }
}

// New creates a Client.
func New(opts ...Option) *Client {
	c := &Client{httpClient: &http.Client{Timeout: 10 * time.Second}}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Client) endpointURL(region string) string {
	if c.baseURL != "" {
		return c.baseURL
	}
	return fmt.Sprintf("https://management.%s.kiro.dev/", region)
}

type limitsResponse struct {
	NextDateReset        float64 `json:"nextDateReset"`
	OverageConfiguration struct {
		OverageStatus string `json:"overageStatus"`
	} `json:"overageConfiguration"`
	SubscriptionInfo struct {
		SubscriptionTitle string `json:"subscriptionTitle"`
	} `json:"subscriptionInfo"`
	UsageBreakdownList []struct {
		ResourceType                 string  `json:"resourceType"`
		Currency                     string  `json:"currency"`
		CurrentUsageWithPrecision    float64 `json:"currentUsageWithPrecision"`
		UsageLimitWithPrecision      float64 `json:"usageLimitWithPrecision"`
		CurrentOveragesWithPrecision float64 `json:"currentOveragesWithPrecision"`
		OverageCapWithPrecision      float64 `json:"overageCapWithPrecision"`
		OverageCharges               float64 `json:"overageCharges"`
		NextDateReset                float64 `json:"nextDateReset"`
	} `json:"usageBreakdownList"`
}

// Get fetches the credit usage of the current period.
func (c *Client) Get(ctx context.Context, r Request) (Usage, error) {
	if r.Token == "" || r.Region == "" || r.ProfileARN == "" {
		return Usage{}, fmt.Errorf("kirousage: token, region and profile ARN are required")
	}

	body, err := json.Marshal(map[string]any{
		"origin":          origin,
		"profileArn":      r.ProfileARN,
		"resourceType":    resourceType,
		"isEmailRequired": false,
	})
	if err != nil {
		return Usage{}, fmt.Errorf("kirousage: marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpointURL(r.Region), bytes.NewReader(body))
	if err != nil {
		return Usage{}, fmt.Errorf("kirousage: create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.Token)
	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("X-Amz-Target", amzTarget)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return Usage{}, fmt.Errorf("kirousage: do request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, errBodyLimit))
		return Usage{}, fmt.Errorf("kirousage: status %d: %s", resp.StatusCode, errBody)
	}

	var parsed limitsResponse
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, respBodyLimit), &parsed); err != nil {
		return Usage{}, fmt.Errorf("kirousage: decode response: %w", err)
	}

	for _, b := range parsed.UsageBreakdownList {
		if b.ResourceType != creditType {
			continue
		}
		reset := b.NextDateReset
		if reset == 0 {
			reset = parsed.NextDateReset
		}
		return Usage{
			Plan:       parsed.SubscriptionInfo.SubscriptionTitle,
			Used:       b.CurrentUsageWithPrecision,
			Limit:      b.UsageLimitWithPrecision,
			Overage:    b.CurrentOveragesWithPrecision,
			OverageCap: b.OverageCapWithPrecision,
			OverageUSD: b.OverageCharges,
			OverageOn:  parsed.OverageConfiguration.OverageStatus == "ENABLED",
			ResetsAt:   int64(reset),
			Currency:   b.Currency,
		}, nil
	}
	return Usage{}, fmt.Errorf("kirousage: response has no %s breakdown", creditType)
}
