package nir

import (
	"strings"
	"testing"
)

func TestSchema5MigrateFromV4(t *testing.T) {
	raw := []byte(`{
  "schemaVersion": 4,
  "types": [],
  "entry": "main",
  "functions": [
    {
      "name": "main",
      "params": [],
      "result": 3,
      "body": []
    }
  ]
}`)
	m, err := DecodeBytes(raw, DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeBytes v4 失败：%v", err)
	}
	if m.SchemaVersion != SchemaVersion {
		t.Fatalf("迁移后 schemaVersion = %d，期望 %d", m.SchemaVersion, SchemaVersion)
	}
	if m.OriginalSchemaVersion != 4 {
		t.Fatalf("OriginalSchemaVersion = %d，期望 4", m.OriginalSchemaVersion)
	}
	if err := Verify(m); err != nil {
		t.Fatalf("Verify 迁移后模块失败：%v", err)
	}
}

func TestVerifyErrorThrowAndTry(t *testing.T) {
	errTypeID := FirstComposite
	msg := String("boom")
	newErr := Expr{Op: OpNewError, Type: errTypeID, Operand: &msg}
	errLocal := Expr{Op: OpLocal, Name: "e"}
	msgField := Expr{Op: OpField, Name: "message", Operand: &errLocal}
	nameField := Expr{Op: OpField, Name: "name", Operand: &errLocal}
	stackField := Expr{Op: OpField, Name: "stack", Operand: &errLocal}
	one := Number(1)
	two := Number(2)

	m := &Module{
		SchemaVersion: SchemaVersion,
		Types: []TypeDef{
			{ID: errTypeID, Kind: TypeKindError},
		},
		Entry: "main",
		Functions: []Function{
			{
				Name:   "main",
				Params: []Param{},
				Result: TypeVoid,
				Body: []Stmt{
					{
						Op:        OpTry,
						HasCatch:  true,
						CatchName: "e",
						Type:      errTypeID,
						Body: []Stmt{
							{Op: OpThrow, Value: &newErr},
						},
						Catch: []Stmt{
							{Op: OpPrint, Value: &nameField},
							{Op: OpPrint, Value: &msgField},
							{Op: OpPrint, Value: &stackField},
						},
						HasFinally: true,
						Finally: []Stmt{
							{Op: OpPrint, Value: &one},
						},
					},
				},
			},
			{
				Name:   "alwaysEnds",
				Params: []Param{},
				Result: TypeNumber,
				Body: []Stmt{
					{
						Op:       OpTry,
						HasCatch: true,
						Body: []Stmt{
							{Op: OpThrow, Value: &newErr},
						},
						Catch: []Stmt{
							{Op: OpReturn, Value: &two},
						},
					},
				},
			},
		},
	}

	data, err := EncodeBytes(m)
	if err != nil {
		t.Fatalf("EncodeBytes 失败：%v", err)
	}
	decoded, err := DecodeBytes(data, DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeBytes 失败：%v", err)
	}
	if err := Verify(decoded); err != nil {
		t.Fatalf("Verify 失败：%v", err)
	}
}

func TestVerifyErrorRejections(t *testing.T) {
	errTypeID := FirstComposite
	num := Number(42)
	errLocal := Expr{Op: OpLocal, Name: "e"}
	badField := Expr{Op: OpField, Name: "code", Operand: &errLocal}

	cases := []struct {
		name string
		body []Stmt
		want string
	}{
		{
			name: "throw 非 error 类型",
			body: []Stmt{{Op: OpThrow, Value: &num}},
			want: "nir.throw-type",
		},
		{
			name: "try 缺少 catch 和 finally",
			body: []Stmt{{Op: OpTry, Body: []Stmt{}}},
			want: "nir.missing",
		},
		{
			name: "error 未知属性",
			body: []Stmt{
				{
					Op:        OpTry,
					HasCatch:  true,
					CatchName: "e",
					Type:      errTypeID,
					Body:      []Stmt{},
					Catch:     []Stmt{{Op: OpDiscard, Value: &badField}},
				},
			},
			want: "nir.unknown-field",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Module{
				SchemaVersion: SchemaVersion,
				Types:         []TypeDef{{ID: errTypeID, Kind: TypeKindError}},
				Entry:         "main",
				Functions: []Function{
					{Name: "main", Params: []Param{}, Result: TypeVoid, Body: tc.body},
				},
			}
			err := Verify(m)
			if err == nil {
				t.Fatalf("期望失败（%s），实际通过", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误 = %v，期望包含 %s", err, tc.want)
			}
		})
	}
}
