package kirousage

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const limitsFixture = `{
  "nextDateReset": 1.7987616E9,
  "overageConfiguration": {"overageStatus": "ENABLED"},
  "subscriptionInfo": {"subscriptionTitle": "KIRO POWER"},
  "usageBreakdownList": [{
    "resourceType": "CREDIT",
    "currency": "USD",
    "currentUsageWithPrecision": 99369.2,
    "usageLimitWithPrecision": 10000.0,
    "currentOveragesWithPrecision": 89369.2,
    "overageCapWithPrecision": 250000.0,
    "overageCharges": 3574.77,
    "nextDateReset": 1.7987616E9
  }]
}`

func TestClient_Get(t *testing.T) {
	var gotTarget, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTarget = r.Header.Get("X-Amz-Target")
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		_, _ = io.WriteString(w, limitsFixture)
	}))
	defer srv.Close()

	u, err := New(WithBaseURL(srv.URL)).Get(context.Background(), Request{Token: "tok", Region: "us-east-1", ProfileARN: "arn"})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotTarget != amzTarget || gotAuth != "Bearer tok" || gotBody["profileArn"] != "arn" {
		t.Fatalf("request target=%q auth=%q body=%v", gotTarget, gotAuth, gotBody)
	}
	want := Usage{Plan: "KIRO POWER", Used: 99369.2, Limit: 10000, Overage: 89369.2, OverageCap: 250000,
		OverageUSD: 3574.77, OverageOn: true, ResetsAt: 1798761600, Currency: "USD"}
	if u != want {
		t.Fatalf("usage = %+v, want %+v", u, want)
	}
}

func TestClient_GetErrors(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   string
	}{
		"http error":   {http.StatusForbidden, `{"message":"denied"}`, "status 403"},
		"no credit":    {http.StatusOK, `{"usageBreakdownList":[{"resourceType":"OTHER"}]}`, "no CREDIT breakdown"},
		"invalid json": {http.StatusOK, `{`, "decode response"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			_, err := New(WithBaseURL(srv.URL)).Get(context.Background(), Request{Token: "t", Region: "r", ProfileARN: "a"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestClient_GetRequiresCredentials(t *testing.T) {
	if _, err := New().Get(context.Background(), Request{Token: "t", Region: "r"}); err == nil {
		t.Fatal("expected error without profile ARN")
	}
}
