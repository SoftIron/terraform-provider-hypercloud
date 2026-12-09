package provider

import (
	"strings"
	"testing"
)

func ptrF(f float64) *float64 { return &f }
func ptrI(i int64) *int64     { return &i }
func ptrS(s string) *string   { return &s }

func TestBuildInstantiateDataBasic(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{
		CPU:      ptrF(2),
		VCPU:     ptrI(4),
		MemoryMB: ptrI(2048),
	})
	for _, want := range []string{`CPU = "2"`, `VCPU = "4"`, `MEMORY = "2048"`} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestBuildInstantiateDataCPUTrimsTrailingZeros(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{CPU: ptrF(0.5)})
	if !strings.Contains(got, `CPU = "0.5"`) {
		t.Errorf("expected CPU = \"0.5\", got:\n%s", got)
	}
	got = buildInstantiateData(vmTemplateInputs{CPU: ptrF(2.0)})
	if !strings.Contains(got, `CPU = "2"`) {
		t.Errorf("expected CPU = \"2\" (no trailing zeros), got:\n%s", got)
	}
}

func TestBuildInstantiateDataContextDeterministic(t *testing.T) {
	in := vmTemplateInputs{Context: map[string]string{"B": "2", "A": "1", "C": "3"}}
	got := buildInstantiateData(in)
	// Keys must be sorted to keep output stable (avoid perpetual diffs).
	if !strings.Contains(got, `CONTEXT = [ A = "1", B = "2", C = "3" ]`) {
		t.Errorf("context not deterministic/sorted:\n%s", got)
	}
}

func TestBuildInstantiateDataContextEscaping(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{Context: map[string]string{"K": `a"b`}})
	if !strings.Contains(got, `K = "a\"b"`) {
		t.Errorf("quote not escaped:\n%s", got)
	}
}

func TestBuildInstantiateDataNICsAndSecurityGroups(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{
		NICs: []vmNICInput{
			{NetworkID: ptrI(7), SecurityGroups: []int64{3, 4}},
			{NetworkID: ptrI(8)}, // inherits default SGs
		},
		SecurityGroups: []int64{0},
	})
	if !strings.Contains(got, `NIC = [ NETWORK_ID = "7", SECURITY_GROUPS = "3,4" ]`) {
		t.Errorf("explicit NIC SGs wrong:\n%s", got)
	}
	if !strings.Contains(got, `NIC = [ NETWORK_ID = "8", SECURITY_GROUPS = "0" ]`) {
		t.Errorf("default NIC SGs not inherited:\n%s", got)
	}
}

func TestBuildInstantiateDataDiskSize(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{DiskSizeMB: ptrI(40960)})
	if !strings.Contains(got, `DISK = [ SIZE = "40960" ]`) {
		t.Errorf("disk size override wrong:\n%s", got)
	}
}

func TestBuildInstantiateDataNICAttributes(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{
		NICs: []vmNICInput{{
			NetworkID:      ptrI(7),
			IP:             ptrS("10.0.0.5"),
			Model:          ptrS("virtio"),
			VirtioQueues:   ptrS("4"),
			SecurityGroups: []int64{3},
		}},
	})
	want := `NIC = [ NETWORK_ID = "7", IP = "10.0.0.5", MODEL = "virtio", VIRTIO_QUEUES = "4", SECURITY_GROUPS = "3" ]`
	if !strings.Contains(got, want) {
		t.Errorf("NIC attributes wrong:\nwant %s\ngot:\n%s", want, got)
	}
}

func TestBuildInstantiateDataNICAttributesOmittedWhenUnset(t *testing.T) {
	// An unset optional attribute must not emit an empty key, which the API
	// would treat as a real (blank) value.
	got := buildInstantiateData(vmTemplateInputs{NICs: []vmNICInput{{NetworkID: ptrI(7)}}})
	for _, unwanted := range []string{"MODEL", "IP =", "VIRTIO_QUEUES"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unset attribute %q was emitted:\n%s", unwanted, got)
		}
	}
}

func TestBuildInstantiateDataDisksPreserveOrder(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{
		Disks: []vmDiskInput{
			{ImageID: ptrI(3), SizeMB: ptrI(40960)},
			{ImageID: ptrI(5), DevPrefix: ptrS("sd")},
			{ImageID: ptrI(5), DevPrefix: ptrS("sd"), Target: ptrS("sdc")},
		},
	})
	wants := []string{
		`DISK = [ IMAGE_ID = "3", SIZE = "40960" ]`,
		`DISK = [ IMAGE_ID = "5", DEV_PREFIX = "sd" ]`,
		`DISK = [ IMAGE_ID = "5", TARGET = "sdc", DEV_PREFIX = "sd" ]`,
	}
	prev := -1
	for _, want := range wants {
		idx := strings.Index(got, want)
		if idx == -1 {
			t.Fatalf("missing %s in:\n%s", want, got)
		}
		// The API matches DISK overrides positionally, so declared order must
		// survive into the emitted template.
		if idx < prev {
			t.Errorf("disk order not preserved for %s:\n%s", want, got)
		}
		prev = idx
	}
}

func TestBuildInstantiateDataDiskSizeAndDisksAreIndependent(t *testing.T) {
	// The schema forbids configuring both, but the builder must not silently
	// merge them if one ever reaches it alone.
	got := buildInstantiateData(vmTemplateInputs{Disks: []vmDiskInput{{ImageID: ptrI(1)}}})
	if strings.Contains(got, "SIZE") {
		t.Errorf("disk block without size_mb should not emit SIZE:\n%s", got)
	}
}

func TestBuildInstantiateDataRawAppendedLast(t *testing.T) {
	got := buildInstantiateData(vmTemplateInputs{
		VCPU:    ptrI(1),
		RawData: `OS = [ ARCH = "x86_64" ]`,
	})
	vcpuIdx := strings.Index(got, "VCPU")
	rawIdx := strings.Index(got, "OS = [")
	if vcpuIdx == -1 || rawIdx == -1 || rawIdx < vcpuIdx {
		t.Errorf("raw data should be appended after generated blocks:\n%s", got)
	}
	if !strings.HasSuffix(got, "\n") {
		t.Errorf("output should end with newline:\n%q", got)
	}
}

func TestBuildInstantiateDataEmpty(t *testing.T) {
	if got := buildInstantiateData(vmTemplateInputs{}); got != "" {
		t.Errorf("expected empty string for empty inputs, got %q", got)
	}
}
