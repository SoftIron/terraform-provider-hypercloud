package provider

import (
	"fmt"
	"sort"
	"strings"
)

// vmTemplateInputs is the structured, provider-internal representation of the
// VM template-shaping arguments. It is intentionally plain (no Terraform types)
// so the override builder can be unit-tested in isolation.
type vmTemplateInputs struct {
	CPU        *float64          // CPU = physical CPU share
	VCPU       *int64            // VCPU = virtual CPU count
	MemoryMB   *int64            // MEMORY in MB
	DiskSizeMB *int64            // DISK=[SIZE=...] override (best-effort; see docs)
	Disks      []vmDiskInput     // DISK=[ IMAGE_ID="..", SIZE="..", ... ], one per entry
	Context    map[string]string // CONTEXT=[ k="v", ... ]
	NICs       []vmNICInput      // NIC=[ NETWORK_ID="..", SECURITY_GROUPS=".." ]
	// SecurityGroups applied at the VM level when no NIC carries them. Security
	// groups attach to NICs; if NICs are present these are merged into each NIC
	// that does not specify its own.
	SecurityGroups []int64
	// RawData is appended verbatim after generated blocks so advanced users can
	// override anything.
	RawData string
}

type vmNICInput struct {
	NetworkID      *int64
	SecurityGroups []int64
	Model          *string
	IP             *string
	VirtioQueues   *string
}

type vmDiskInput struct {
	ImageID   *int64
	SizeMB    *int64
	Target    *string
	DevPrefix *string
}

// buildInstantiateData composes a HyperCloud template-override string from the
// structured inputs. The output is deterministic (sorted context keys) so it
// does not cause spurious diffs.
func buildInstantiateData(in vmTemplateInputs) string {
	var b strings.Builder

	if in.CPU != nil {
		fmt.Fprintf(&b, "CPU = \"%s\"\n", trimFloat(*in.CPU))
	}
	if in.VCPU != nil {
		fmt.Fprintf(&b, "VCPU = \"%d\"\n", *in.VCPU)
	}
	if in.MemoryMB != nil {
		fmt.Fprintf(&b, "MEMORY = \"%d\"\n", *in.MemoryMB)
	}
	if in.DiskSizeMB != nil {
		fmt.Fprintf(&b, "DISK = [ SIZE = \"%d\" ]\n", *in.DiskSizeMB)
	}

	// One DISK block per entry, in declared order: the API matches disk
	// overrides to the template positionally, so order is load-bearing and must
	// not be sorted.
	for _, d := range in.Disks {
		var parts []string
		if d.ImageID != nil {
			parts = append(parts, fmt.Sprintf("IMAGE_ID = \"%d\"", *d.ImageID))
		}
		if d.SizeMB != nil {
			parts = append(parts, fmt.Sprintf("SIZE = \"%d\"", *d.SizeMB))
		}
		if d.Target != nil {
			parts = append(parts, fmt.Sprintf("TARGET = \"%s\"", escapeTemplateValue(*d.Target)))
		}
		if d.DevPrefix != nil {
			parts = append(parts, fmt.Sprintf("DEV_PREFIX = \"%s\"", escapeTemplateValue(*d.DevPrefix)))
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "DISK = [ %s ]\n", strings.Join(parts, ", "))
		}
	}

	if len(in.Context) > 0 {
		keys := make([]string, 0, len(in.Context))
		for k := range in.Context {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var pairs []string
		for _, k := range keys {
			pairs = append(pairs, fmt.Sprintf("%s = \"%s\"", k, escapeTemplateValue(in.Context[k])))
		}
		fmt.Fprintf(&b, "CONTEXT = [ %s ]\n", strings.Join(pairs, ", "))
	}

	// Default VM-level security groups, used to fill NICs that omit their own.
	defaultSGs := joinInts(in.SecurityGroups)

	if len(in.NICs) > 0 {
		for _, nic := range in.NICs {
			var parts []string
			if nic.NetworkID != nil {
				parts = append(parts, fmt.Sprintf("NETWORK_ID = \"%d\"", *nic.NetworkID))
			}
			if nic.IP != nil {
				parts = append(parts, fmt.Sprintf("IP = \"%s\"", escapeTemplateValue(*nic.IP)))
			}
			if nic.Model != nil {
				parts = append(parts, fmt.Sprintf("MODEL = \"%s\"", escapeTemplateValue(*nic.Model)))
			}
			if nic.VirtioQueues != nil {
				parts = append(parts, fmt.Sprintf("VIRTIO_QUEUES = \"%s\"", escapeTemplateValue(*nic.VirtioQueues)))
			}
			sgs := joinInts(nic.SecurityGroups)
			if sgs == "" {
				sgs = defaultSGs
			}
			if sgs != "" {
				parts = append(parts, fmt.Sprintf("SECURITY_GROUPS = \"%s\"", sgs))
			}
			if len(parts) > 0 {
				fmt.Fprintf(&b, "NIC = [ %s ]\n", strings.Join(parts, ", "))
			}
		}
	}

	if raw := strings.TrimSpace(in.RawData); raw != "" {
		b.WriteString(raw)
		if !strings.HasSuffix(raw, "\n") {
			b.WriteString("\n")
		}
	}

	return b.String()
}

// trimFloat renders a float without a trailing ".0" so "2" stays "2".
func trimFloat(f float64) string {
	s := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", f), "0"), ".")
	if s == "" || s == "-" {
		return "0"
	}
	return s
}

// escapeTemplateValue escapes embedded double quotes for HyperCloud template values.
func escapeTemplateValue(v string) string {
	return strings.ReplaceAll(v, "\"", "\\\"")
}

// joinInts renders a slice of ints as a comma-separated string.
func joinInts(in []int64) string {
	if len(in) == 0 {
		return ""
	}
	parts := make([]string, len(in))
	for i, v := range in {
		parts[i] = fmt.Sprintf("%d", v)
	}
	return strings.Join(parts, ",")
}
