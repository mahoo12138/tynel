package nir

import "testing"

// FuzzNIRDecodeAndVerify 对任意字节流执行 NIR 解码、校验与往返编码，验证零 panic 与零死循环。
func FuzzNIRDecodeAndVerify(f *testing.F) {
	f.Add([]byte(`{"schema":6,"functions":[]}`))
	f.Add([]byte(`{"schema":6,"entry":"main","functions":[{"name":"main","result":{"kind":"void"},"body":[]}]}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`not-json`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		mod, err := DecodeBytes(raw, DefaultLimits())
		if err != nil || mod == nil {
			return
		}
		if err := Verify(mod); err == nil {
			if _, encErr := EncodeBytes(mod); encErr != nil {
				t.Fatalf("verified NIR module failed EncodeBytes: %v", encErr)
			}
		}
	})
}
