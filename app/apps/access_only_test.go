package apps

import "testing"

func TestNarrowing(t *testing.T) {
	a, b, c := "0e3c3a52-0000-4000-8000-0000000000a1", "0e3c3a52-0000-4000-8000-0000000000b1", "0e3c3a52-0000-4000-8000-0000000000c1"
	role, _ := RoleOf("editor")
	acc := func(only map[string][]string, grants map[string]Level) Access {
		return MemberAccess("editor", EncodeGrantsOnly(role, grants, only))
	}
	whole := acc(nil, nil)
	if whole.Narrowed(SecPages) || !whole.Sees(SecPages, a) {
		t.Fatal("a section nobody narrowed is whole")
	}
	part := acc(map[string][]string{SecPages: {a, b, a, "not an id"}}, nil)
	if ids, ok := part.Only(SecPages); !ok || len(ids) != 2 || !part.Sees(SecPages, a) || part.Sees(SecPages, c) {
		t.Fatalf("narrowed to %v %v", ids, ok)
	}
	// A narrowing left with nothing opens nothing; it never widens.
	none := acc(map[string][]string{SecPages: {"junk"}}, nil)
	if !none.Narrowed(SecPages) || none.Sees(SecPages, a) {
		t.Fatal("a narrowing with no ids must open nothing")
	}
	// Only sections that can be narrowed, and only open ones.
	if acc(map[string][]string{SecUsers: {a}}, map[string]Level{SecUsers: Manage}).Narrowed(SecUsers) {
		t.Fatal("Users cannot be narrowed")
	}
	if acc(map[string][]string{SecPages: {a}}, map[string]Level{SecPages: None}).Narrowed(SecPages) {
		t.Fatal("a closed section has nothing to narrow")
	}
	// Covers: the whole covers a part; a part covers a part within it, not the whole nor another part.
	smaller := acc(map[string][]string{SecPages: {a}}, nil)
	other := acc(map[string][]string{SecPages: {c}}, nil)
	closed := acc(nil, map[string]Level{SecPages: None})
	for _, tc := range []struct {
		name string
		x, y Access
		want bool
	}{
		{"whole>part", whole, part, true}, {"part>smaller", part, smaller, true}, {"part>itself", part, part, true},
		{"part>whole", part, whole, false}, {"part>other", part, other, false}, {"smaller>part", smaller, part, false},
		{"part>closed", part, closed, true}, {"owner>part", owner(), part, true}, {"part>owner", part, owner(), false},
	} {
		if got := tc.x.Covers(tc.y); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// A form's id is not a UUID; a comma or a space is no id.
	forms := acc(map[string][]string{SecForms: {"contact", "a,b", "no good", "order_2"}}, map[string]Level{SecForms: Manage})
	if ids, _ := forms.Only(SecForms); len(ids) != 2 || !forms.Sees(SecForms, "contact") || !forms.Sees(SecForms, "order_2") || forms.Sees(SecForms, "a") || forms.Sees(SecForms, "b") {
		t.Fatalf("forms narrowed to %v", ids)
	}
	// An owner is never narrowed; the levels are read as before.
	if owner().Narrowed(SecPages) || part.Level(SecPages) != Edit || len(ParseGrants(EncodeGrantsOnly(role, nil, map[string][]string{SecPages: {a}}))) != 0 {
		t.Fatal("levels changed by a narrowing")
	}
}
