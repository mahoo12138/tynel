package backend

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

type stubBackend struct {
	prepared *Prepared
}

func (s *stubBackend) Name() string { return "stub" }

func (s *stubBackend) Prepare(root string) (*Prepared, error) {
	return s.prepared, nil
}

func (s *stubBackend) Build(_ context.Context, prepared *Prepared, req Request) (*Result, error) {
	return &Result{
		BuildTag: "stub_" + req.ArtifactSHA256,
		Routes:   prepared.Routes,
	}, nil
}

func (s *stubBackend) VerifyPostBuild(*Prepared) error { return nil }

func TestBackendContractRoundTrip(t *testing.T) {
	var b Backend = &stubBackend{
		prepared: &Prepared{
			Backend: "stub",
			Config: Config{
				Target:     "darwin/arm64",
				SupportDir: "bridge/go/support",
				CGOEnabled: "0",
			},
			Toolchain: ToolchainIdentity{
				ToolchainVersion: "tynel-toolchain/1",
				BuildMode:        "overlay",
				UpstreamGo:       "go1.27.3",
			},
			Routes: ToolRoutes{
				Go:       "/sdk/bin/go",
				Compile:  "/work/compile",
				Link:     "/sdk/pkg/tool/darwin_arm64/link",
				Asm:      "/sdk/pkg/tool/darwin_arm64/asm",
				Toolexec: "/work/toolexec",
			},
		},
	}

	if b.Name() != "stub" {
		t.Fatalf("Name()=%q，期望 stub", b.Name())
	}
	prep, err := b.Prepare("/project")
	if err != nil {
		t.Fatalf("Prepare 失败：%v", err)
	}
	res, err := b.Build(context.Background(), prep, Request{
		Root:           "/project",
		SnapshotPath:   "/project/snap.nir.json",
		OutputPath:     "/project/out/app",
		ArtifactSHA256: "abc",
	})
	if err != nil {
		t.Fatalf("Build 失败：%v", err)
	}
	if res.BuildTag != "stub_abc" || res.Routes.Link != "/sdk/pkg/tool/darwin_arm64/link" {
		t.Fatalf("Build 返回异常：%+v", res)
	}
	if err := b.VerifyPostBuild(prep); err != nil {
		t.Fatalf("VerifyPostBuild 失败：%v", err)
	}

	raw, err := json.Marshal(prep.Routes)
	if err != nil {
		t.Fatalf("ToolRoutes 序列化失败：%v", err)
	}
	var decoded ToolRoutes
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("ToolRoutes 反序列化失败：%v", err)
	}
	if decoded != prep.Routes {
		t.Fatalf("ToolRoutes 往返不符：%+v != %+v", decoded, prep.Routes)
	}
}

func TestValidateProfileAndConfigJSON(t *testing.T) {
	for _, valid := range []string{ProfileNone, ProfileCPU, ProfileMem} {
		if err := ValidateProfile(valid); err != nil {
			t.Errorf("ValidateProfile(%q) 应通过，实际 %v", valid, err)
		}
	}
	err := ValidateProfile("gpu")
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "build.bad-profile" || diagnostic.ExitCode(err) != diagnostic.ExitUsage {
		t.Fatalf("ValidateProfile(\"gpu\") 应返回用法错误 build.bad-profile，实际 %v", err)
	}

	raw, err := json.Marshal(Config{Target: "darwin/arm64", SupportDir: "bridge/go/support", CGOEnabled: "0"})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"target":"darwin/arm64","supportDir":"bridge/go/support","cgoEnabled":"0"}` {
		t.Errorf("默认 Config 不应输出 debug/profile 字段：%s", raw)
	}
}
