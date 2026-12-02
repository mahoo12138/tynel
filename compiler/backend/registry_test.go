package backend

import (
	"context"
	"errors"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

type regStubBackend struct{ name string }

func (s regStubBackend) Name() string                      { return s.name }
func (s regStubBackend) Prepare(string) (*Prepared, error) { return &Prepared{Backend: s.name}, nil }
func (s regStubBackend) VerifyPostBuild(*Prepared) error   { return nil }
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
	t.Cleanup(func() { Unregister("test-stub") })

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

	// 未知后端应返回 Usage / build.unknown-backend
	_, _, err = Create("nonexistent-backend")
	var diag *diagnostic.Diagnostic
	if !errors.As(err, &diag) || diag.Code != "build.unknown-backend" || diag.Category != diagnostic.Usage {
		t.Fatalf("Create(nonexistent-backend) err = %v, want build.unknown-backend (Usage)", err)
	}

	// 已知内置后端若未编入/未注册，应返回 Capability / build.backend-not-compiled
	Unregister("c99")
	_, _, err = Create("c99")
	if !errors.As(err, &diag) || diag.Code != "build.backend-not-compiled" || diag.Category != diagnostic.Capability {
		t.Fatalf("Create(unregistered c99) err = %v, want build.backend-not-compiled (Capability)", err)
	}
}
