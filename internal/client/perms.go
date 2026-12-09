package client

import (
	"fmt"
	"strings"
)

// HyperCloud permission bits, in the octal-digit convention shared with
// OpenNebula: each of the three digits (owner, group, other) is the sum of
// USE=4, MANAGE=2 and ADMIN=1. So "660" grants use+manage to the owner and the
// group, and nothing to others.
const (
	permUse    = 4
	permManage = 2
	permAdmin  = 1
)

// ParsePerms converts a three-digit octal permission string into the flat
// boolean form the PATCH permissions endpoint expects.
func ParsePerms(s string) (Perms, error) {
	var p Perms
	s = strings.TrimSpace(s)
	if len(s) != 3 {
		return p, fmt.Errorf("permissions must be exactly three octal digits (owner, group, other), got %q", s)
	}
	digits := make([]int, 3)
	for i, r := range s {
		if r < '0' || r > '7' {
			return p, fmt.Errorf("permissions digit %d must be 0-7, got %q", i+1, string(r))
		}
		digits[i] = int(r - '0')
	}
	p.OwnerUse, p.OwnerManage, p.OwnerAdmin = decodePermDigit(digits[0])
	p.GroupUse, p.GroupManage, p.GroupAdmin = decodePermDigit(digits[1])
	p.OtherUse, p.OtherManage, p.OtherAdmin = decodePermDigit(digits[2])
	return p, nil
}

// String renders permissions back into the three-digit octal form, so a value
// read from the API can be compared against the configured string.
func (p Permissions) String() string {
	return fmt.Sprintf("%d%d%d", p.Owner.digit(), p.Group.digit(), p.Other.digit())
}

func (b PermBits) digit() int {
	var d int
	if b.Use {
		d += permUse
	}
	if b.Manage {
		d += permManage
	}
	if b.Admin {
		d += permAdmin
	}
	return d
}

func decodePermDigit(d int) (use, manage, admin bool) {
	return d&permUse != 0, d&permManage != 0, d&permAdmin != 0
}
