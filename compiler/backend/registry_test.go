package backend

import (
	"context"
	"testing"
)

type regStubBackend struct{ name string }

func (s regStubBackend) Name() string                       { return s.name }
func (s regStubBackend) Prepare(string) (*Prepared, error)  { return &Prepared{Backend: s.name}, nil }
func (s regStubBackend) VerifyPostBuild(*Prepared) error    { return nil }
func (s regStubBackend) Build(context.Context, *Prepared, Request) (*Result, error) {
	return &Result{}, nil
}

func TestBackendRegistry(t *testing.T) {
	caps := Capabilities{
		Name:              "test-stub",
		ABIVersion:        "tynel-runtime-abi/2",
		NIRContract:       "tynel-nir/6-frozen",
		RequiresGoRuntime: false,
		Targets:           []string{"darwin/arm64"},
	}
	Register(caps, func() Backend { return regStubBackend{name: "test-stub"} })

	gotCaps, ok := Describe("test-stub")
	if !ok || gotCaps.ABIVersion != "tynel-runtime-abi/2" || gotCaps.RequiresGoRuntime {
		t.Fatalf("Describe(test-stub) = (%+v, %v)", gotCaps, ok)
	}

	be, createdCaps, err := Create("test-stub")
	if err != nil {
		t.Fatalf("Create(test-stub) failed: %v", err)
	}
	if be.Name() != "test-stub" || createdCaps.NIRContract != "tynel-nir/6-frozen" {
		t.Fatalf("unexpected backend: name=%q caps=%+v", be.Name(), createdCaps)
	}

	if _, _, err := Create("nonexistent-backend"); err == nil {
		t.Fatal("Create(nonexistent-backend) should return error")
	}
}
