package client

import "testing"

func TestParsePerms(t *testing.T) {
	p, err := ParsePerms("660")
	if err != nil {
		t.Fatalf("parse 660: %v", err)
	}
	// 6 = USE(4) + MANAGE(2), so admin stays off and "other" gets nothing.
	if !p.OwnerUse || !p.OwnerManage || p.OwnerAdmin {
		t.Errorf("owner bits wrong: %+v", p)
	}
	if !p.GroupUse || !p.GroupManage || p.GroupAdmin {
		t.Errorf("group bits wrong: %+v", p)
	}
	if p.OtherUse || p.OtherManage || p.OtherAdmin {
		t.Errorf("other bits should all be off: %+v", p)
	}
}

func TestParsePermsAllBits(t *testing.T) {
	p, err := ParsePerms("777")
	if err != nil {
		t.Fatalf("parse 777: %v", err)
	}
	for name, bit := range map[string]bool{
		"owner_use": p.OwnerUse, "owner_manage": p.OwnerManage, "owner_admin": p.OwnerAdmin,
		"group_use": p.GroupUse, "group_manage": p.GroupManage, "group_admin": p.GroupAdmin,
		"other_use": p.OtherUse, "other_manage": p.OtherManage, "other_admin": p.OtherAdmin,
	} {
		if !bit {
			t.Errorf("%s not set by 777", name)
		}
	}
}

func TestParsePermsRejectsInvalid(t *testing.T) {
	for _, in := range []string{"", "66", "6600", "680", "abc", "-60"} {
		if _, err := ParsePerms(in); err == nil {
			t.Errorf("expected error for %q", in)
		}
	}
}

func TestPermissionsStringRoundTrip(t *testing.T) {
	for _, want := range []string{"000", "600", "640", "660", "700", "755", "777"} {
		p, err := ParsePerms(want)
		if err != nil {
			t.Fatalf("parse %s: %v", want, err)
		}
		read := Permissions{
			Owner: PermBits{Use: p.OwnerUse, Manage: p.OwnerManage, Admin: p.OwnerAdmin},
			Group: PermBits{Use: p.GroupUse, Manage: p.GroupManage, Admin: p.GroupAdmin},
			Other: PermBits{Use: p.OtherUse, Manage: p.OtherManage, Admin: p.OtherAdmin},
		}
		if got := read.String(); got != want {
			t.Errorf("round trip %s -> %s", want, got)
		}
	}
}
