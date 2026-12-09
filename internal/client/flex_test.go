package client

import (
	"encoding/json"
	"testing"
)

// The live Manifold API returns numeric fields either as JSON numbers or as
// quoted strings (e.g. "state": "3"). These tests lock in the tolerant decoding.

func TestFlexIntDecoding(t *testing.T) {
	cases := map[string]int{
		`3`:     3,
		`"3"`:   3,
		`"0"`:   0,
		`null`:  0,
		`""`:    0,
		`"2.0"`: 2,
		`42`:    42,
	}
	for in, want := range cases {
		var f flexInt
		if err := json.Unmarshal([]byte(in), &f); err != nil {
			t.Errorf("unmarshal %s: %v", in, err)
			continue
		}
		if f.Int() != want {
			t.Errorf("flexInt(%s) = %d, want %d", in, f.Int(), want)
		}
	}

	var bad flexInt
	if err := json.Unmarshal([]byte(`"notanumber"`), &bad); err == nil {
		t.Error("expected error for non-numeric string")
	}
}

func TestFlexIntInStruct(t *testing.T) {
	// Mirrors the real-cluster payload that previously failed to decode.
	body := `{"instance":{"id":"4713","name":"vm","state":"3","lcm_state":"3","start_time":"1700000000"}}`
	var resp InstanceResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Instance.ID.Int() != 4713 || resp.Instance.State.Code() != StateActive {
		t.Errorf("got id=%d state=%d", resp.Instance.ID.Int(), resp.Instance.State.Code())
	}
	if resp.Instance.StartTime.String() != "1700000000" {
		t.Errorf("start_time = %q", resp.Instance.StartTime.String())
	}
}

func TestVMStateDecoding(t *testing.T) {
	// The live cluster returns the state as a lowercase name, e.g. "pending".
	cases := map[string]struct {
		code int
		name string
	}{
		`"pending"`: {StatePending, "PENDING"},
		`"active"`:  {StateActive, "ACTIVE"},
		`"ACTIVE"`:  {StateActive, "ACTIVE"},
		`"done"`:    {StateDone, "DONE"},
		`3`:         {StateActive, "ACTIVE"},
		`"8"`:       {StatePoweroff, "POWEROFF"},
		`null`:      {StateInit, "INIT"},
	}
	for in, want := range cases {
		var s vmState
		if err := json.Unmarshal([]byte(in), &s); err != nil {
			t.Errorf("unmarshal %s: %v", in, err)
			continue
		}
		if s.Code() != want.code || s.Name() != want.name {
			t.Errorf("vmState(%s) = (%d,%q), want (%d,%q)", in, s.Code(), s.Name(), want.code, want.name)
		}
	}

	// An unrecognised name keeps the raw name and reports code -1.
	var s vmState
	if err := json.Unmarshal([]byte(`"weird_state"`), &s); err != nil {
		t.Fatal(err)
	}
	if s.Code() != -1 || s.Name() != "WEIRD_STATE" {
		t.Errorf("unknown state = (%d,%q)", s.Code(), s.Name())
	}
}

func TestFlexStrDecoding(t *testing.T) {
	cases := map[string]string{
		`"hello"`:      "hello",
		`42`:           "42",
		`"42"`:         "42",
		`null`:         "",
		`"1700000000"`: "1700000000",
	}
	for in, want := range cases {
		var f flexStr
		if err := json.Unmarshal([]byte(in), &f); err != nil {
			t.Errorf("unmarshal %s: %v", in, err)
			continue
		}
		if f.String() != want {
			t.Errorf("flexStr(%s) = %q, want %q", in, f.String(), want)
		}
	}
}

func TestFlexIntsDecoding(t *testing.T) {
	var c Cluster
	if err := json.Unmarshal([]byte(`{"id":"0","hosts":["1","2",3]}`), &c); err != nil {
		t.Fatalf("decode: %v", err)
	}
	got := c.Hosts.Ints()
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Errorf("hosts = %v", got)
	}
}
