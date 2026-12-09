package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func fastPoll(t *testing.T) {
	t.Helper()
	old := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = old })
}

func TestWaitForNetworkGone(t *testing.T) {
	fastPoll(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			_, _ = w.Write([]byte(`{"network":{"id":9,"name":"n"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if err := c.WaitForNetworkGone(context.Background(), 9); err != nil {
		t.Fatalf("WaitForNetworkGone: %v", err)
	}
	if calls.Load() < 3 {
		t.Fatalf("expected at least 3 polls, got %d", calls.Load())
	}
}

func TestWaitForGoneTimesOut(t *testing.T) {
	fastPoll(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"security_group":{"id":4,"name":"sg"}}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if err := c.WaitForSecurityGroupGone(ctx, 4); err == nil {
		t.Fatal("expected timeout error for never-deleted security group")
	}
}

func TestWaitForImageReadyLockedThenReady(t *testing.T) {
	fastPoll(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := "LOCKED"
		if calls.Add(1) >= 3 {
			state = "READY"
		}
		fmt.Fprintf(w, `{"image":{"id":7,"name":"img","state":%q}}`, state)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	img, err := c.WaitForImageReady(context.Background(), 7)
	if err != nil {
		t.Fatalf("WaitForImageReady: %v", err)
	}
	if NormalizeImageState(img.State.String()) != "READY" {
		t.Fatalf("state = %s, want READY", img.State.String())
	}
}

func TestWaitForImageReadyNumericStates(t *testing.T) {
	fastPoll(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := "4" // LOCKED
		if calls.Add(1) >= 2 {
			state = "1" // READY
		}
		fmt.Fprintf(w, `{"image":{"id":7,"name":"img","state":%q}}`, state)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.WaitForImageReady(context.Background(), 7); err != nil {
		t.Fatalf("WaitForImageReady numeric: %v", err)
	}
}

func TestWaitForImageReadyErrorState(t *testing.T) {
	fastPoll(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"image":{"id":7,"name":"img","state":"ERROR"}}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.WaitForImageReady(context.Background(), 7); err == nil {
		t.Fatal("expected error for image in ERROR state")
	}
}

func TestWaitToleratesTransientServerErrors(t *testing.T) {
	fastPoll(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch {
		case n == 2 || n == 3: // two transient blips mid-wait
			w.WriteHeader(http.StatusBadGateway)
		case n >= 4:
			_, _ = w.Write([]byte(`{"instance":{"id":1,"name":"vm","state":3}}`))
		default:
			_, _ = w.Write([]byte(`{"instance":{"id":1,"name":"vm","state":1}}`))
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	inst, err := c.WaitForInstanceStable(context.Background(), 1)
	if err != nil {
		t.Fatalf("transient 502s should be tolerated: %v", err)
	}
	if inst.State.Code() != StateActive {
		t.Fatalf("state = %d, want ACTIVE", inst.State.Code())
	}
}

func TestWaitFailsAfterRepeatedServerErrors(t *testing.T) {
	fastPoll(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.WaitForInstanceStable(context.Background(), 1); err == nil {
		t.Fatal("expected failure after persistent 503s")
	}
}

func TestWaitAbortsOnNonRetryableError(t *testing.T) {
	fastPoll(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.WaitForInstanceStable(context.Background(), 1); err == nil {
		t.Fatal("expected immediate failure on 403")
	}
	if calls.Load() != 1 {
		t.Fatalf("403 should not be retried; polled %d times", calls.Load())
	}
}

func TestNormalizeImageState(t *testing.T) {
	cases := map[string]string{
		"1":      "READY",
		"4":      "LOCKED",
		"ready":  "READY",
		"ERROR":  "ERROR",
		"5":      "ERROR",
		"weird":  "WEIRD",
		" 2 ":    "USED",
		"used":   "USED",
		"delete": "DELETE",
	}
	for in, want := range cases {
		if got := NormalizeImageState(in); got != want {
			t.Errorf("NormalizeImageState(%q) = %q, want %q", in, got, want)
		}
	}
}
