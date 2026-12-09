package client

import "testing"

// twoNICInstance mirrors the shape of a HDoHC Ceph storage node: a public NIC
// and a replication NIC, each on its own network.
func twoNICInstance() *Instance {
	return &Instance{Template: Template{"NIC": []any{
		map[string]any{
			"NIC_ID": "0", "NETWORK_ID": "3", "NETWORK": "public",
			"IP": "10.0.0.5", "MAC": "02:00:0a:00:00:05",
		},
		map[string]any{
			"NIC_ID": "1", "NETWORK_ID": "4", "NETWORK": "replication",
			"IP": "192.168.5.9", "MAC": "02:00:c0:a8:05:09",
		},
	}}}
}

func TestInstanceNICsKeepAddressesWithTheirInterface(t *testing.T) {
	nics := twoNICInstance().NICs()
	if len(nics) != 2 {
		t.Fatalf("got %d NICs, want 2", len(nics))
	}
	if nics[1].NetworkID != "4" || nics[1].IP != "192.168.5.9" {
		t.Errorf("second NIC = %+v", nics[1])
	}
	if nics[0].Network != "public" || nics[0].MAC != "02:00:0a:00:00:05" {
		t.Errorf("first NIC = %+v", nics[0])
	}
}

func TestInstanceNICsSelectableByNetworkID(t *testing.T) {
	// This is the property that makes `nics` safe where ip_addresses[1] is not:
	// an IPv6 address on the public NIC must not move the replication address.
	inst := twoNICInstance()
	nic0 := inst.Template["NIC"].([]any)[0].(map[string]any)
	nic0["IP6_GLOBAL"] = "2001:db8::5"

	var replication string
	for _, n := range inst.NICs() {
		if n.NetworkID == "4" {
			replication = n.IP
		}
	}
	if replication != "192.168.5.9" {
		t.Errorf("replication IP = %q, want 192.168.5.9", replication)
	}

	// And the documented hazard still holds for the flat list, which is why
	// the structured attribute exists.
	if ips := inst.IPAddresses(); ips[1] == "192.168.5.9" {
		t.Error("expected the added IPv6 address to shift ip_addresses indices")
	}
}

func TestInstanceNICsSingleObjectForm(t *testing.T) {
	// The API renders a lone NIC as an object rather than a one-element list.
	inst := &Instance{Template: Template{"NIC": map[string]any{
		"NIC_ID": "0", "NETWORK_ID": "3", "IP": "10.0.0.5",
	}}}
	nics := inst.NICs()
	if len(nics) != 1 || nics[0].IP != "10.0.0.5" {
		t.Fatalf("got %+v", nics)
	}
}

func TestInstanceNICsSkipsBlankValues(t *testing.T) {
	inst := &Instance{Template: Template{"NIC": []any{
		map[string]any{"NIC_ID": "0", "IP": "", "MAC": "   ", "NETWORK_ID": "3"},
	}}}
	n := inst.NICs()[0]
	if n.IP != "" || n.MAC != "" {
		t.Errorf("blank values should read as absent: %+v", n)
	}
	if n.NetworkID != "3" {
		t.Errorf("NetworkID = %q", n.NetworkID)
	}
}

func TestIPAddressesUnchangedByNICRefactor(t *testing.T) {
	ips := twoNICInstance().IPAddresses()
	if len(ips) != 2 || ips[0] != "10.0.0.5" || ips[1] != "192.168.5.9" {
		t.Errorf("IPAddresses = %v", ips)
	}
}

func TestObservedPowerState(t *testing.T) {
	cases := map[int]struct {
		want string
		ok   bool
	}{
		StateActive:     {PowerRunning, true},
		StatePoweroff:   {PowerPoweroff, true},
		StateUndeployed: {PowerPoweroff, true},
		StateStopped:    {PowerPoweroff, true},
		StateSuspended:  {PowerSuspended, true},
		StatePending:    {"", false},
		StateCloning:    {"", false},
	}
	for state, want := range cases {
		got, ok := ObservedPowerState(state)
		if got != want.want || ok != want.ok {
			t.Errorf("ObservedPowerState(%d) = (%q,%v), want (%q,%v)", state, got, ok, want.want, want.ok)
		}
	}
}

func TestPowerPlan(t *testing.T) {
	steps, err := PowerPlan(StateActive, PowerRunning)
	if err != nil || len(steps) != 0 {
		t.Errorf("running->running should be no-op, got %v err %v", steps, err)
	}

	steps, err = PowerPlan(StatePoweroff, PowerRunning)
	if err != nil || len(steps) != 1 || steps[0].Action != "resume" || steps[0].Target != StateActive {
		t.Errorf("poweroff->running wrong: %v err %v", steps, err)
	}

	steps, err = PowerPlan(StateActive, PowerPoweroff)
	if err != nil || len(steps) != 1 || steps[0].Action != "poweroff" {
		t.Errorf("active->poweroff wrong: %v err %v", steps, err)
	}

	// Suspended -> poweroff requires resume then poweroff.
	steps, err = PowerPlan(StateSuspended, PowerPoweroff)
	if err != nil || len(steps) != 2 || steps[0].Action != "resume" || steps[1].Action != "poweroff" {
		t.Errorf("suspended->poweroff wrong: %v err %v", steps, err)
	}

	// Poweroff -> suspended requires resume then suspend.
	steps, err = PowerPlan(StatePoweroff, PowerSuspended)
	if err != nil || len(steps) != 2 || steps[0].Action != "resume" || steps[1].Action != "suspend" {
		t.Errorf("poweroff->suspended wrong: %v err %v", steps, err)
	}

	// Unknown desired state is an error.
	if _, err := PowerPlan(StateActive, "bogus"); err == nil {
		t.Error("expected error for unknown desired state")
	}

	// Transitional current state cannot transition.
	if _, err := PowerPlan(StatePending, PowerRunning); err == nil {
		t.Error("expected error transitioning from PENDING")
	}
}
