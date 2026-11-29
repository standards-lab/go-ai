package ai_test

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/internal/aitest"
)

func retrying(t *testing.T, policy ai.RetryPolicy, jitter func(time.Duration) time.Duration, steps ...aitest.Step) (*ai.Client, *aitest.Script) {
	t.Helper()
	c, s := aitest.Retrying(t, ai.TranscribeRoute, policy, steps...)
	ai.SetJitter(c, jitter)
	return c, s
}

func whole(d time.Duration) time.Duration { return d }

func TestRetryAfter(t *testing.T) {
	cases := []struct {
		name       string
		retryAfter func(now time.Time) string
		wait       time.Duration
	}{
		{"seconds", func(time.Time) string { return "3" }, 3 * time.Second},
		{"zero seconds", func(time.Time) string { return "0" }, 0},
		{"HTTP date", func(now time.Time) string { return now.Add(5 * time.Second).UTC().Format(http.TimeFormat) }, 5 * time.Second},
		{"HTTP date passed", func(now time.Time) string { return now.Add(-time.Minute).UTC().Format(http.TimeFormat) }, 0},
		{"negative", func(time.Time) string { return "-3" }, time.Second},
		{"unreadable", func(time.Time) string { return "soon" }, time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, s := retrying(t, aitest.Policy, whole,
					aitest.Step{Status: http.StatusTooManyRequests, RetryAfter: tc.retryAfter(time.Now())},
					aitest.Step{Status: http.StatusOK, Body: aitest.OKReply})
				if _, err := c.Generate(t.Context(), aitest.Hello()); err != nil {
					t.Fatalf("Generate: %v", err)
				}
				if len(s.Sent) != 2 {
					t.Fatalf("%d requests sent, want 2", len(s.Sent))
				}
				if got := s.Sent[1].At.Sub(s.Sent[0].At); got != tc.wait {
					t.Errorf("waited %v, want %v", got, tc.wait)
				}
			})
		})
	}
}

func TestRetryReturnsAtOnce(t *testing.T) {
	cases := []struct {
		name       string
		retryAfter string
		timeout    time.Duration
		want       time.Duration
	}{
		{"Retry-After over the most delay", "11", 0, 11 * time.Second},
		{"Retry-After too long to hold", "99999999999999999999", 0, time.Duration(math.MaxInt64)},
		{"Retry-After past the deadline", "5", 4 * time.Second, 5 * time.Second},
		{"backoff past the deadline", "", 500 * time.Millisecond, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tc.timeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.timeout)
					defer cancel()
				}
				c, s := retrying(t, aitest.Policy, whole,
					aitest.Step{Status: http.StatusServiceUnavailable, Body: "busy", RetryAfter: tc.retryAfter},
					aitest.Step{Status: http.StatusOK, Body: aitest.OKReply})
				start := time.Now()
				_, err := c.Generate(ctx, aitest.Hello())
				apiErr, ok := errors.AsType[*ai.APIError](err)
				if !ok || apiErr.Status != http.StatusServiceUnavailable || string(apiErr.Body) != "busy" {
					t.Fatalf("Generate error = %v, want the 503's *APIError", err)
				}
				if apiErr.RetryAfter != tc.want {
					t.Errorf("APIError.RetryAfter = %v, want %v", apiErr.RetryAfter, tc.want)
				}
				if waited := time.Since(start); waited != 0 {
					t.Errorf("waited %v, want none", waited)
				}
				if len(s.Sent) != 1 {
					t.Errorf("%d requests sent, want 1", len(s.Sent))
				}
			})
		})
	}
}

func TestRetryAfterExhausted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		date := time.Now().Add(2*time.Second + 8*time.Second).UTC().Format(http.TimeFormat)
		c, s := retrying(t, ai.RetryPolicy{MaxAttempts: 2, MaxDelay: 10 * time.Second}, whole,
			aitest.Step{Status: http.StatusTooManyRequests, RetryAfter: "2"},
			aitest.Step{Status: http.StatusTooManyRequests, RetryAfter: date})
		_, err := c.Generate(t.Context(), aitest.Hello())
		apiErr, ok := errors.AsType[*ai.APIError](err)
		if !ok || apiErr.Status != http.StatusTooManyRequests {
			t.Fatalf("Generate error = %v, want the 429's *APIError", err)
		}
		if apiErr.RetryAfter != 8*time.Second {
			t.Errorf("APIError.RetryAfter = %v, want 8s, the date's wait from the second reply", apiErr.RetryAfter)
		}
		if len(s.Sent) != 2 {
			t.Errorf("%d requests sent, want 2", len(s.Sent))
		}
	})
}

func TestRetryBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var caps []time.Duration
		half := func(d time.Duration) time.Duration {
			caps = append(caps, d)
			return d / 2
		}
		p := ai.RetryPolicy{MaxAttempts: 6, BaseDelay: time.Second, MaxDelay: 5 * time.Second}
		c, s := retrying(t, p, half, aitest.Step{Status: http.StatusServiceUnavailable})
		if _, err := c.Generate(t.Context(), aitest.Hello()); err == nil {
			t.Fatal("Generate succeeded, want the 503's *APIError")
		}
		want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second}
		if !slices.Equal(caps, want) {
			t.Errorf("backoff caps = %v, want %v", caps, want)
		}
		if len(s.Sent) != len(want)+1 {
			t.Fatalf("%d requests sent, want %d", len(s.Sent), len(want)+1)
		}
		for i, d := range want {
			if got := s.Sent[i+1].At.Sub(s.Sent[i].At); got != d/2 {
				t.Errorf("wait %d = %v, want %v", i+1, got, d/2)
			}
		}
	})
}
