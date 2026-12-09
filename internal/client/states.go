package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// HyperCloud VM STATE values (Instance.State).
const (
	StateInit           = 0
	StatePending        = 1
	StateHold           = 2
	StateActive         = 3
	StateStopped        = 4
	StateSuspended      = 5
	StateDone           = 6
	StateFailedLegacy   = 7
	StatePoweroff       = 8
	StateUndeployed     = 9
	StateCloning        = 10
	StateCloningFailure = 11
)

// LCMRunning is the LCM_STATE of an ACTIVE VM whose hypervisor domain is
// running. LCM_STATE refines STATE only while STATE is ACTIVE; codes follow
// OpenNebula numbering. RUNNING does not imply the guest OS has finished booting.
const LCMRunning = 3

// lcmFailureNames are the LCM_STATE codes in which an ACTIVE VM's last
// lifecycle operation failed; the VM will not progress without operator action.
var lcmFailureNames = map[int]string{
	36: "BOOT_FAILURE", 37: "BOOT_MIGRATE_FAILURE", 38: "PROLOG_MIGRATE_FAILURE",
	39: "PROLOG_FAILURE", 40: "EPILOG_FAILURE", 41: "EPILOG_STOP_FAILURE",
	42: "EPILOG_UNDEPLOY_FAILURE", 44: "PROLOG_MIGRATE_POWEROFF_FAILURE",
	46: "PROLOG_MIGRATE_SUSPEND_FAILURE", 47: "BOOT_UNDEPLOY_FAILURE",
	48: "BOOT_STOPPED_FAILURE", 49: "PROLOG_RESUME_FAILURE",
	50: "PROLOG_UNDEPLOY_FAILURE", 61: "PROLOG_MIGRATE_UNKNOWN_FAILURE",
}

// lcmCodeNames maps every LCM_STATE name this package understands onto its
// code: RUNNING plus the reverse of lcmFailureNames.
var lcmCodeNames = func() map[string]int {
	m := map[string]int{"RUNNING": LCMRunning}
	for code, name := range lcmFailureNames {
		m[name] = code
	}
	return m
}()

// lcmCode decodes a raw LCM_STATE: a numeric code, or a name (any case) among
// RUNNING and the failure names. ok is false when the API omitted it; an
// unrecognised name yields -1 (treated as transitional).
func lcmCode(raw string) (code int, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(raw); err == nil {
		return n, true
	}
	if n, found := lcmCodeNames[strings.ToUpper(raw)]; found {
		return n, true
	}
	return -1, true
}

var stateNames = map[int]string{
	StateInit:           "INIT",
	StatePending:        "PENDING",
	StateHold:           "HOLD",
	StateActive:         "ACTIVE",
	StateStopped:        "STOPPED",
	StateSuspended:      "SUSPENDED",
	StateDone:           "DONE",
	StateFailedLegacy:   "FAILED",
	StatePoweroff:       "POWEROFF",
	StateUndeployed:     "UNDEPLOYED",
	StateCloning:        "CLONING",
	StateCloningFailure: "CLONING_FAILURE",
}

// StateName returns the human-readable name for a VM STATE value.
func StateName(state int) string {
	if n, ok := stateNames[state]; ok {
		return n
	}
	return fmt.Sprintf("UNKNOWN(%d)", state)
}

// stateCodes is the reverse of stateNames (upper-case NAME -> code).
var stateCodes = func() map[string]int {
	m := make(map[string]int, len(stateNames))
	for code, name := range stateNames {
		m[name] = code
	}
	return m
}()

func stateCodeByName(name string) (int, bool) {
	c, ok := stateCodes[strings.ToUpper(name)]
	return c, ok
}

// vmState decodes a VM state that the Manifold API may return as a numeric code
// (3), a numeric string ("3"), or a state name ("active"/"PENDING"). It exposes
// both the numeric Code() used by the lifecycle logic and the human Name().
type vmState struct {
	code int
	name string
}

func newVMState(code int) vmState { return vmState{code: code, name: StateName(code)} }

// Code returns the numeric state (or -1 for an unrecognised name).
func (s vmState) Code() int { return s.code }

// Name returns the upper-case state name.
func (s vmState) Name() string {
	if s.name != "" {
		return s.name
	}
	return StateName(s.code)
}

// MarshalJSON emits the numeric code (sufficient for round-tripping in tests).
func (s vmState) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Itoa(s.code)), nil
}

func (s *vmState) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		s.code, s.name = 0, StateName(0)
		return nil
	}
	if b[0] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		b = []byte(strings.TrimSpace(str))
	}
	if len(b) == 0 {
		s.code, s.name = 0, StateName(0)
		return nil
	}
	if n, err := strconv.Atoi(string(b)); err == nil {
		s.code, s.name = n, StateName(n)
		return nil
	}
	name := strings.ToUpper(string(b))
	s.name = name
	if c, ok := stateCodeByName(name); ok {
		s.code = c
	} else {
		s.code = -1
	}
	return nil
}

// IsTerminalFailure reports whether a state means the VM creation can never
// succeed and polling should stop with an error.
func IsTerminalFailure(state int) bool {
	switch state {
	case StateDone, StateFailedLegacy, StateCloningFailure:
		return true
	default:
		return false
	}
}

// IsStableRunning reports whether a state is a stable, non-transitioning target
// suitable as a create/poll success condition. ACTIVE counts as stable only
// while its LCM_STATE is RUNNING; an omitted LCM_STATE falls back to STATE
// alone.
func IsStableRunning(state int, lcmState string) bool {
	if state == StateActive {
		code, ok := lcmCode(lcmState)
		return !ok || code == LCMRunning
	}
	switch state {
	case StateHold, StatePoweroff, StateSuspended, StateStopped, StateUndeployed:
		return true
	default:
		return false
	}
}

// LCMFailure reports whether the last lifecycle operation of an ACTIVE VM
// failed, naming the failing LCM_STATE. Only ACTIVE VMs can fail at the LCM
// level, so any other state yields false.
func LCMFailure(state int, lcmState string) (string, bool) {
	if state != StateActive {
		return "", false
	}
	code, ok := lcmCode(lcmState)
	if !ok {
		return "", false
	}
	name, failed := lcmFailureNames[code]
	if !failed {
		return "", false
	}
	return name, true
}

// Managed power-state target values for the hypercloud_vm desired_power_state
// attribute.
const (
	PowerRunning   = "running"
	PowerPoweroff  = "poweroff"
	PowerSuspended = "suspended"
)

// ObservedPowerState maps a VM STATE onto one of the managed power states. The
// second return reports whether the state is one we surface as a power state
// (so drift detection can skip transitional states like PENDING/CLONING).
func ObservedPowerState(state int) (string, bool) {
	switch state {
	case StateActive:
		return PowerRunning, true
	case StatePoweroff, StateUndeployed, StateStopped:
		return PowerPoweroff, true
	case StateSuspended:
		return PowerSuspended, true
	default:
		return "", false
	}
}

// PowerStep is a single action + the state it should drive the VM toward.
type PowerStep struct {
	Action string
	Target int
}

// PowerPlan computes the sequence of actions needed to move a VM from its
// current state to the desired managed power state. It returns an empty slice
// when the VM is already in the desired state.
func PowerPlan(current int, desired string) ([]PowerStep, error) {
	resume := PowerStep{Action: "resume", Target: StateActive}
	switch desired {
	case PowerRunning:
		if current == StateActive {
			return nil, nil
		}
		if isResumable(current) {
			return []PowerStep{resume}, nil
		}
	case PowerPoweroff:
		if current == StatePoweroff {
			return nil, nil
		}
		if current == StateActive {
			return []PowerStep{{Action: "poweroff", Target: StatePoweroff}}, nil
		}
		if isResumable(current) {
			return []PowerStep{resume, {Action: "poweroff", Target: StatePoweroff}}, nil
		}
	case PowerSuspended:
		if current == StateSuspended {
			return nil, nil
		}
		if current == StateActive {
			return []PowerStep{{Action: "suspend", Target: StateSuspended}}, nil
		}
		if isResumable(current) {
			return []PowerStep{resume, {Action: "suspend", Target: StateSuspended}}, nil
		}
	default:
		return nil, fmt.Errorf("unsupported desired_power_state %q", desired)
	}
	return nil, &PowerTransitionError{Current: current, Desired: desired}
}

// PowerTransitionError reports that a VM cannot be driven from the state it is
// currently in to the requested one. It is a typed error so the provider can
// name the blocking state in a diagnostic rather than re-parsing a string.
type PowerTransitionError struct {
	// Current is the VM's numeric state at the time the plan was computed.
	Current int
	// Desired is the requested desired_power_state value.
	Desired string
}

func (e *PowerTransitionError) Error() string {
	return fmt.Sprintf("cannot transition VM in state %s to %q; wait for a stable state and retry",
		e.CurrentName(), e.Desired)
}

// CurrentName is the human-readable form of the blocking state.
func (e *PowerTransitionError) CurrentName() string { return StateName(e.Current) }

// isResumable reports whether a VM in this state can be brought back to ACTIVE
// via the "resume" action.
func isResumable(state int) bool {
	switch state {
	case StatePoweroff, StateSuspended, StateStopped, StateUndeployed:
		return true
	default:
		return false
	}
}

// InstanceNIC is one parsed NIC entry from an instance's deployment template.
// Every field is best-effort: the template is free-form and drivers vary in
// which keys they populate, so absent keys yield empty strings.
type InstanceNIC struct {
	NICID     string
	NetworkID string
	Network   string
	IP        string
	IP6       string
	IP6Global string
	IP6ULA    string
	MAC       string
}

// nicIPKeys is the order in which a NIC's addresses are appended to the flat
// IPAddresses list. It matches the field order of InstanceNIC, so the two views
// present the same addresses in the same sequence.
var nicIPKeys = []string{"IP", "IP6", "IP6_GLOBAL", "IP6_ULA"}

// NICs extracts the instance's NIC entries in template order, preserving the
// association between an interface and its addresses. Prefer this over
// IPAddresses for multi-NIC VMs, where positional indexing into a flat address
// list cannot tell which interface an address belongs to.
func (i *Instance) NICs() []InstanceNIC {
	if i.Template == nil {
		return nil
	}
	var nics []InstanceNIC
	for _, entry := range asSlice(i.Template["NIC"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		nics = append(nics, InstanceNIC{
			NICID:     templateString(m, "NIC_ID"),
			NetworkID: templateString(m, "NETWORK_ID"),
			Network:   templateString(m, "NETWORK"),
			IP:        templateString(m, "IP"),
			IP6:       templateString(m, "IP6"),
			IP6Global: templateString(m, "IP6_GLOBAL"),
			IP6ULA:    templateString(m, "IP6_ULA"),
			MAC:       templateString(m, "MAC"),
		})
	}
	return nics
}

// IPAddresses flattens every NIC's addresses into one ordered list, on a
// best-effort basis. The flattening loses the NIC association, so consumers that
// need to identify a specific interface should use NICs instead.
func (i *Instance) IPAddresses() []string {
	if i.Template == nil {
		return nil
	}
	var ips []string
	for _, entry := range asSlice(i.Template["NIC"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range nicIPKeys {
			if s := templateString(m, key); s != "" {
				ips = append(ips, s)
			}
		}
	}
	return ips
}

// templateString reads a string value from a free-form template entry, treating
// a missing key, a non-string value, or a blank string alike as absent.
func templateString(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// asSlice normalises a template value that may be a single object or a list of
// objects into a slice.
func asSlice(v any) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return t
	default:
		return []any{t}
	}
}

// HyperCloud image states. The API may return the state as a numeric code or a
// name; NormalizeImageState maps both onto the canonical upper-case name.
var imageStateNames = map[string]string{
	"0":  "INIT",
	"1":  "READY",
	"2":  "USED",
	"3":  "DISABLED",
	"4":  "LOCKED",
	"5":  "ERROR",
	"6":  "CLONE",
	"7":  "DELETE",
	"8":  "USED_PERS",
	"9":  "LOCKED_USED",
	"10": "LOCKED_USED_PERS",
}

// NormalizeImageState maps a raw image state (numeric code or name, any case)
// onto the canonical upper-case state name. Unknown values are returned
// upper-cased so callers can still log them.
func NormalizeImageState(raw string) string {
	s := strings.TrimSpace(raw)
	if name, ok := imageStateNames[s]; ok {
		return name
	}
	return strings.ToUpper(s)
}

// imageStateReady reports whether a normalized image state means the image is
// usable as a VM disk source.
func imageStateReady(state string) bool {
	switch state {
	case "READY", "USED", "USED_PERS":
		return true
	default:
		return false
	}
}

// imageStateFailed reports whether a normalized image state is a terminal
// failure for image creation.
func imageStateFailed(state string) bool {
	switch state {
	case "ERROR", "DELETE":
		return true
	default:
		return false
	}
}
