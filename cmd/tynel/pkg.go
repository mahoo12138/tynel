package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/manifest"
)

// initCommand 初始化一个新的 Tynel 项目骨架（tynel.json 与 src/main.ts）。
func (a *app) initCommand(args []string) error {
	var dir, name string
	var seenName bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--name" || strings.HasPrefix(arg, "--name="):
			if seenName {
				return duplicateOption("init", "--name")
			}
			seenName = true
			val, used, err := optionValue("init", "--name", arg, args, i)
			if err != nil {
				return err
			}
			name = val
			i += used
		case strings.HasPrefix(arg, "-"):
			return diagnostic.New(diagnostic.Usage, "cli.bad-flag", "init 不认识选项 %q；用 tynel help init 查看参数", arg)
		case dir == "":
			dir = arg
		default:
			return diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "init 最多接受一个目录参数：%q", arg)
		}
	}
	if dir == "" {
		dir = "."
	}
	m, err := manifest.Init(dir, name)
	if err != nil {
		return err
	}
	absDir, _ := filepath.Abs(dir)
	fmt.Fprintf(a.stdout, "已初始化 Tynel 项目 %s（%s）\n", m.Name, absDir)
	fmt.Fprintf(a.stdout, "  清单  %s\n", manifest.ManifestFile)
	fmt.Fprintf(a.stdout, "  入口  %s\n", m.Entry)
	return nil
}

type pkgArgs struct {
	root   string
	json   bool
	action string
}

func parsePkgArgs(sub string, args []string, allowAction bool) (pkgArgs, error) {
	var parsed pkgArgs
	var seenRoot, seenJSON bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--root" || strings.HasPrefix(arg, "--root="):
			if seenRoot {
				return parsed, duplicateOption("pkg "+sub, "--root")
			}
			seenRoot = true
			val, used, err := optionValue("pkg "+sub, "--root", arg, args, i)
			if err != nil {
				return parsed, err
			}
			parsed.root = val
			i += used
		case arg == "--json":
			if seenJSON {
				return parsed, duplicateOption("pkg "+sub, "--json")
			}
			seenJSON = true
			parsed.json = true
		case strings.HasPrefix(arg, "-"):
			return parsed, diagnostic.New(diagnostic.Usage, "cli.bad-flag", "pkg %s 不认识选项 %q；用 tynel help pkg 查看参数", sub, arg)
		case allowAction && parsed.action == "":
			parsed.action = arg
		default:
			return parsed, diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "pkg %s 不接受额外参数：%q", sub, arg)
		}
	}
	return parsed, nil
}

func resolvePkgProjectRoot(explicitRoot string) (string, error) {
	if explicitRoot != "" {
		return explicitRoot, nil
	}
	if dir, ok := manifest.FindProjectRoot("."); ok {
		return dir, nil
	}
	if err := manifest.CheckNPMTrap("."); err != nil {
		return "", err
	}
	return "", diagnostic.New(diagnostic.Environment, "manifest.missing",
		"当前目录及上级目录中找不到 %s；用 --root 指定项目目录或运行 tynel init", manifest.ManifestFile)
}

// pkgCommand 管理 Tynel 原生包依赖与锁文件：lock、verify、list、cache。
func (a *app) pkgCommand(args []string) error {
	if len(args) == 0 {
		return diagnostic.New(diagnostic.Usage, "cli.missing-argument", "pkg 需要子命令：lock、verify、list 或 cache")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "lock":
		parsed, err := parsePkgArgs(sub, rest, false)
		if err != nil {
			return err
		}
		dir, err := resolvePkgProjectRoot(parsed.root)
		if err != nil {
			return err
		}
		lock, _, err := manifest.Resolve(dir)
		if err != nil {
			return err
		}
		lockSHA, err := manifest.WriteLockAtomic(dir, lock)
		if err != nil {
			return err
		}
		if parsed.json {
			return a.writeJSONOut(map[string]any{
				"root":       lock.Root,
				"lockfile":   manifest.LockFile,
				"lockSha256": lockSHA,
				"packages":   lock.Packages,
			})
		}
		fmt.Fprintf(a.stdout, "已写入 %s（%d 个依赖包，SHA256 %s）\n", manifest.LockFile, len(lock.Packages), shortSHA(lockSHA))
		for _, pkg := range lock.Packages {
			fmt.Fprintf(a.stdout, "  %-24s %-10s %-8s %s\n", pkg.Name, pkg.Version, pkg.SourceType, shortSHA(pkg.TreeSHA256))
		}
		return nil

	case "verify":
		parsed, err := parsePkgArgs(sub, rest, false)
		if err != nil {
			return err
		}
		dir, err := resolvePkgProjectRoot(parsed.root)
		if err != nil {
			return err
		}
		lock, _, lockSHA, err := manifest.Verify(dir)
		if err != nil {
			return err
		}
		if parsed.json {
			return a.writeJSONOut(map[string]any{
				"verified":   true,
				"root":       lock.Root,
				"lockSha256": lockSHA,
				"packages":   lock.Packages,
			})
		}
		fmt.Fprintf(a.stdout, "ok: %s 校验通过（%d 个依赖包，SHA256 %s）\n", manifest.LockFile, len(lock.Packages), shortSHA(lockSHA))
		return nil

	case "list":
		parsed, err := parsePkgArgs(sub, rest, false)
		if err != nil {
			return err
		}
		dir, err := resolvePkgProjectRoot(parsed.root)
		if err != nil {
			return err
		}
		ws, err := manifest.OpenWorkspace(dir)
		if err != nil {
			return err
		}
		var pkgs []manifest.LockedPackage
		if ws.Lock() != nil {
			pkgs = ws.Lock().Packages
		} else {
			pkgs = []manifest.LockedPackage{}
		}
		if parsed.json {
			return a.writeJSONOut(map[string]any{
				"name":       ws.Manifest().Name,
				"version":    ws.Manifest().Version,
				"lockSha256": ws.LockSHA256(),
				"packages":   pkgs,
			})
		}
		fmt.Fprintf(a.stdout, "%s@%s（%d 个已锁定依赖）\n", ws.Manifest().Name, ws.Manifest().Version, len(pkgs))
		for _, pkg := range pkgs {
			exportKeys := make([]string, 0, len(pkg.Exports))
			for k := range pkg.Exports {
				exportKeys = append(exportKeys, k)
			}
			sort.Strings(exportKeys)
			fmt.Fprintf(a.stdout, "  %-24s %-10s %-8s %s  exports=[%s]\n",
				pkg.Name, pkg.Version, pkg.SourceType, pkg.Source, strings.Join(exportKeys, ", "))
		}
		return nil

	case "cache":
		parsed, err := parsePkgArgs(sub, rest, true)
		if err != nil {
			return err
		}
		action := parsed.action
		if action == "" {
			action = "list"
		}
		dir, err := resolvePkgProjectRoot(parsed.root)
		if err != nil {
			return err
		}
		var lock *manifest.Lockfile
		if _, statErr := os.Stat(filepath.Join(dir, manifest.LockFile)); statErr == nil {
			lock, _, _, err = manifest.LoadLock(dir)
			if err != nil {
				return err
			}
		}
		switch action {
		case "list":
			entries, err := manifest.ListCache(dir, lock)
			if err != nil {
				return err
			}
			if parsed.json {
				return a.writeJSONOut(entries)
			}
			fmt.Fprintf(a.stdout, "归档缓存条目：%d\n", len(entries))
			for _, e := range entries {
				status := "未引用"
				if e.Referenced {
					if e.Valid {
						status = "已锁定"
					} else {
						status = "已损坏"
					}
				}
				fmt.Fprintf(a.stdout, "  %s  %-20s %-10s %s\n", shortSHA(e.ArchiveSHA256), e.PackageName, e.Version, status)
			}
			return nil
		case "verify":
			entries, err := manifest.ListCache(dir, lock)
			if err != nil {
				return err
			}
			bySHA := make(map[string]manifest.CacheEntry, len(entries))
			for _, e := range entries {
				bySHA[e.ArchiveSHA256] = e
				if e.Referenced && !e.Valid {
					return diagnostic.New(diagnostic.Environment, "lock.mismatch",
						"归档缓存 %s 树摘要与 %s 不一致", shortSHA(e.ArchiveSHA256), manifest.LockFile)
				}
			}
			if lock != nil {
				for _, pkg := range lock.Packages {
					if pkg.SourceType == "archive" {
						if _, ok := bySHA[pkg.ArchiveSHA256]; !ok {
							return diagnostic.New(diagnostic.Environment, "pkg.cache-missing",
								"锁定的归档包 %q（%s）不在缓存 %s 中；运行 tynel pkg lock 恢复缓存",
								pkg.Name, shortSHA(pkg.ArchiveSHA256), manifest.CacheDir)
						}
					}
				}
			}
			if parsed.json {
				return a.writeJSONOut(map[string]any{"verified": true, "entries": entries})
			}
			fmt.Fprintf(a.stdout, "ok: 归档缓存校验通过（%d 条记录）\n", len(entries))
			return nil
		case "prune":
			removed, err := manifest.PruneCache(dir, lock)
			if err != nil {
				return err
			}
			if removed == nil {
				removed = []string{}
			}
			if parsed.json {
				return a.writeJSONOut(map[string]any{"removed": removed})
			}
			fmt.Fprintf(a.stdout, "已清理 %d 条未引用归档缓存\n", len(removed))
			return nil
		default:
			return diagnostic.New(diagnostic.Usage, "cli.unknown-topic", "pkg cache 只接受 list、verify 或 prune，收到 %q", action)
		}

	default:
		return diagnostic.New(diagnostic.Usage, "cli.unknown-topic", "pkg 只接受 lock、verify、list 或 cache，收到 %q", sub)
	}
}

func (a *app) writeJSONOut(v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return diagnostic.New(diagnostic.Internal, "cli.encode-failed", "无法序列化 JSON 输出").WithDetail(err.Error())
	}
	if _, err := a.stdout.Write(append(data, '\n')); err != nil {
		return diagnostic.New(diagnostic.Internal, "cli.write-failed", "写出输出失败").WithDetail(err.Error())
	}
	return nil
}
