package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsStableRunningLCM(t *testing.T) {
	tests := []struct {
		state int
		lcm   string
		want  bool
	}{
		{StateActive, "", true},
		{StateActive, "1", false},
		{StateActive, "2", false},
		{StateActive, "3", true},
		{StateActive, "running", true},
		{StateActive, "PROLOG", false},
		{StateActive, "36", false},
		{StatePoweroff, "0", true},
		{StatePending, "", false},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("state_%d_lcm_%q", tc.state, tc.lcm), func(t *testing.T) {
			if got := IsStableRunning(tc.state, tc.lcm); got != tc.want {
				t.Errorf("IsStableRunning(%d, %q) = %v, want %v", tc.state, tc.lcm, got, tc.want)
			}
		})
	}
}

func TestWaitForInstanceStableWaitsForLCMRunning(t *testing.T) {
	old := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = old })

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := StatePending
		lcm := ""
		switch n := atomic.AddInt32(&calls, 1); {
		case n == 1: // PENDING, LCM_STATE not yet reported
		case n == 2:
			state, lcm = StateActive, "1"
		case n == 3:
			state, lcm = StateActive, "2"
		default:
			state, lcm = StateActive, "3"
		}
		_ = json.NewEncoder(w).Encode(InstanceResponse{Instance: Instance{ID: 7, Name: "vm", State: newVMState(state), LCMState: flexStr(lcm)}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	inst, err := c.WaitForInstanceStable(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 4 {
		t.Errorf("server calls = %d, want 4", got)
	}
	if inst == nil {
		t.Fatal("expected the final instance")
	}
	if got := inst.LCMState.String(); got != "3" {
		t.Errorf("returned lcm_state = %q, want %q", got, "3")
	}
}

func TestWaitForInstanceStableFailsOnLCMFailure(t *testing.T) {
	old := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = old })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(InstanceResponse{Instance: Instance{ID: 7, Name: "vm", State: newVMState(StateActive), LCMState: flexStr("36")}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.WaitForInstanceStable(context.Background(), 7)
	if err == nil {
		t.Fatal("expected an LCM failure error, got nil")
	}
	if !strings.Contains(err.Error(), "BOOT_FAILURE") {
		t.Fatalf("expected error to name BOOT_FAILURE, got %v", err)
	}
}

func TestWaitForInstanceStateActiveWaitsForRunning(t *testing.T) {
	old := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = old })

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lcm := "20"
		if atomic.AddInt32(&calls, 1) >= 2 {
			lcm = "3"
		}
		_ = json.NewEncoder(w).Encode(InstanceResponse{Instance: Instance{ID: 7, Name: "vm", State: newVMState(StateActive), LCMState: flexStr(lcm)}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.WaitForInstanceState(context.Background(), 7, StateActive); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Errorf("server calls = %d, want 2", got)
	}
}
