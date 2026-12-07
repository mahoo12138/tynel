package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	checkOnly := flag.Bool("check", false, "校验已提交的覆盖矩阵是否与当前源码一致")
	rootFlag := flag.String("root", ".", "仓库根目录")
	flag.Parse()

	root, err := filepath.Abs(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}

	inv, err := BuildInventory(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}

	jsonBytes, err := FormatJSON(inv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	mdBytes := RenderMarkdown(inv)

	jsonPath := filepath.Join(root, filepath.FromSlash(jsonOutRelPath))
	mdPath := filepath.Join(root, filepath.FromSlash(mdOutRelPath))

	if *checkOnly {
		for _, pair := range []struct {
			path string
			want []byte
		}{{jsonPath, jsonBytes}, {mdPath, mdBytes}} {
			got, rerr := os.ReadFile(pair.path)
			if rerr != nil || !bytes.Equal(got, pair.want) {
				fmt.Fprintf(os.Stderr, "grammar-inventory --check: %s 存在漂移，请重新运行生成器\n", pair.path)
				os.Exit(1)
			}
		}
		fmt.Printf("OK: %d 个 TypeScript 7.0.2 ast.Kind 全部通过六层审计\n", inv.Summary.TotalUpstreamKinds)
		return
	}

	if err := os.MkdirAll(filepath.Dir(jsonPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(jsonPath, jsonBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(mdPath, mdBytes, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "grammar-inventory: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("已生成 %s 与 %s（共 %d 个上游 ast.Kind）\n", jsonOutRelPath, mdOutRelPath, inv.Summary.TotalUpstreamKinds)
}
