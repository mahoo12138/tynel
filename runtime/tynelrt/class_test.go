package tynelrt

import "testing"

func TestClassMetaAndInstanceOf(t *testing.T) {
	id1 := NextClassID()
	id2 := NextClassID()
	if id1 < (1<<32) || id2 != id1+1 {
		t.Fatalf("unexpected dynamic class IDs: %d, %d", id1, id2)
	}

	base := ClassNewMeta(100, nil, 0)
	if base.ClassID != 100 || base.Flags&ClassFlagDynamic != 0 {
		t.Fatalf("unexpected static base meta: %+v", base)
	}
	derived := ClassNewMeta(101, base, 0)
	dynA := ClassNewMeta(0, base, 0)
	dynB := ClassNewMeta(0, base, 0)

	if dynA.Flags&ClassFlagDynamic == 0 || dynA.ClassID < (1<<32) {
		t.Fatalf("expected dynamic flag and >= 2^32 ID: %+v", dynA)
	}
	if dynA == dynB || dynA.ClassID == dynB.ClassID {
		t.Fatalf("expected distinct dynamic class identities: %+v vs %+v", dynA, dynB)
	}

	if !ClassInstanceOf(base, base) {
		t.Fatal("base instanceof base should be true")
	}
	if !ClassInstanceOf(derived, base) {
		t.Fatal("derived instanceof base should be true")
	}
	if ClassInstanceOf(base, derived) {
		t.Fatal("base instanceof derived should be false")
	}
	if !ClassInstanceOf(dynA, base) || !ClassInstanceOf(dynA, dynA) {
		t.Fatal("dynA should match base and itself")
	}
	if ClassInstanceOf(dynA, dynB) || ClassInstanceOf(dynB, dynA) {
		t.Fatal("distinct dynamic classes must not match each other")
	}
	if ClassInstanceOf(nil, base) || ClassInstanceOf(base, nil) {
		t.Fatal("nil meta must return false")
	}
}
