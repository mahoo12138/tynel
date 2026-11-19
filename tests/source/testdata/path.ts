import {
  SEP,
  DELIMITER,
  type ParsedPath,
  join,
  joinAll,
  normalize,
  isAbsolute,
  dirname,
  basename,
  basenameWithoutExt,
  extname,
  relative,
  resolveFrom,
  parse,
  format,
} from "@tynel/path";

function logTag(tag: string, v: string): string {
  console.log(tag);
  return v;
}

function logParsed(p: ParsedPath): void {
  console.log(p.root);
  console.log(p.dir);
  console.log(p.base);
  console.log(p.ext);
  console.log(p.name);
}

function runPathChecks(): void {
  console.log(SEP);
  console.log(DELIMITER);

  console.log(join("/a", "b"));
  console.log(join("a/", "b/"));
  console.log(join("", ""));
  console.log(join("/a", "../b"));
  console.log(join("a/", "."));
  console.log(joinAll([]));
  console.log(joinAll(["", "src", "utils", "..", "main.ts"]));
  console.log(joinAll(["/", "tmp", "中文😀", "a.txt"]));

  console.log(normalize(""));
  console.log(normalize("/"));
  console.log(normalize("///"));
  console.log(normalize("./"));
  console.log(normalize("./."));
  console.log(normalize("a//b/"));
  console.log(normalize("a/./"));
  console.log(normalize("a/.."));
  console.log(normalize("a/../"));
  console.log(normalize("/a/b/../c/"));
  console.log(normalize("../a/../b"));

  console.log(isAbsolute("/tmp/file"));
  console.log(isAbsolute("tmp/file"));
  console.log(isAbsolute(""));

  console.log(dirname(""));
  console.log(dirname("/"));
  console.log(dirname("/a/"));
  console.log(dirname("/a/b/c.txt"));
  console.log(dirname("file.txt"));

  console.log(basename(""));
  console.log(basename("/"));
  console.log(basename("///"));
  console.log(basename("/a/b/"));
  console.log(basename("/a/b/doc.ts"));
  console.log(basenameWithoutExt("/a/b/doc.ts", ".ts"));
  console.log(basenameWithoutExt(".txt", ".txt"));
  console.log(basenameWithoutExt("doc.ts", ".md"));

  console.log(extname("index.html"));
  console.log(extname("index."));
  console.log(extname(".bashrc"));
  console.log(extname(".bashrc.bak"));
  console.log(extname(".."));
  console.log(extname("..a"));
  console.log(extname("../.a"));
  console.log(extname("a.b/c"));

  console.log(relative("/a/b", "/a/b"));
  console.log(relative("/a/b", "/a/c/d"));
  console.log(relative("a/b", "a/c"));
  console.log(relative("a", "a/b/c"));

  console.log(resolveFrom("/a/b", "c/../d/"));
  console.log(resolveFrom("/a/b", "/x/y/"));
  console.log(resolveFrom("", ""));

  const p1 = parse("/a/b/笔记.md/");
  logParsed(p1);
  console.log(format(p1));
  logParsed(parse(""));
  logParsed(parse("/"));
  logParsed(parse("/a/.hidden"));
  logParsed(parse(".hidden.txt"));

  console.log(format({ root: "/", dir: "/home", base: "f.txt", ext: ".wrong", name: "wrong" }));
  console.log(format({ root: "/", dir: "/a", base: "", ext: "txt", name: "note" }));
  console.log(format({ root: "", dir: "", base: "", ext: "", name: "" }));

  console.log(join(logTag("order-a", "/x"), logTag("order-b", "y")));
}

runPathChecks();
