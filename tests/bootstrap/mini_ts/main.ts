import {
  type JsonValue,
  jsonBool,
  jsonNumber,
  jsonString,
  jsonArray,
  jsonObject,
  stringifyJson,
} from "@tynel/json";
import {
  type List,
  listNew,
  listPush,
  listLen,
  listGet,
  mapNew,
  mapSet,
} from "@tynel/collections";
import {
  type StringBuilder,
  sbNew,
  sbAppend,
  sbToString,
  charCodeAt,
  slice,
  formatNumber,
  parseNumber,
} from "@tynel/text";
import { readTextFile } from "@tynel/fs";
import { readStdinAll, writeStdoutLine } from "@tynel/io";
import { sha256StringHex } from "@tynel/crypto";
import { args } from "@tynel/process";

type TokenKind =
  | "eof"
  | "ident"
  | "number"
  | "string"
  | "kw_function"
  | "kw_const"
  | "kw_let"
  | "kw_return"
  | "kw_if"
  | "kw_else"
  | "kw_while"
  | "kw_true"
  | "kw_false"
  | "lparen"
  | "rparen"
  | "lbrace"
  | "rbrace"
  | "comma"
  | "semi"
  | "eq"
  | "eqeq"
  | "neq"
  | "lt"
  | "gt"
  | "plus"
  | "minus"
  | "star"
  | "slash"
  | "bang";

interface Token {
  readonly kind: TokenKind;
  readonly text: string;
}

type Expr =
  | { readonly kind: "num"; readonly value: number }
  | { readonly kind: "bool"; readonly value: boolean }
  | { readonly kind: "str"; readonly value: string }
  | { readonly kind: "ident"; readonly name: string }
  | { readonly kind: "unary"; readonly op: string; readonly operand: Expr }
  | { readonly kind: "binary"; readonly op: string; readonly left: Expr; readonly right: Expr }
  | { readonly kind: "call"; readonly callee: string; readonly args: List<Expr> };

type Stmt =
  | { readonly kind: "var"; readonly isConst: boolean; readonly name: string; readonly init: Expr }
  | { readonly kind: "assign"; readonly name: string; readonly value: Expr }
  | { readonly kind: "return"; readonly value: Expr }
  | { readonly kind: "expr"; readonly expr: Expr }
  | { readonly kind: "if"; readonly cond: Expr; readonly thenBody: List<Stmt>; readonly elseBody: List<Stmt> }
  | { readonly kind: "while"; readonly cond: Expr; readonly body: List<Stmt> }
  | { readonly kind: "func"; readonly name: string; readonly params: List<string>; readonly body: List<Stmt> };

function isIdentStart(c: number): boolean {
  return (c >= 65 && c <= 90) || (c >= 97 && c <= 122) || c === 95;
}

function isDigit(c: number): boolean {
  return c >= 48 && c <= 57;
}

function isIdentPart(c: number): boolean {
  return isIdentStart(c) || isDigit(c);
}

function keywordKind(w: string): TokenKind {
  switch (w) {
    case "function":
      return "kw_function";
    case "const":
      return "kw_const";
    case "let":
      return "kw_let";
    case "return":
      return "kw_return";
    case "if":
      return "kw_if";
    case "else":
      return "kw_else";
    case "while":
      return "kw_while";
    case "true":
      return "kw_true";
    case "false":
      return "kw_false";
    default:
      return "ident";
  }
}

interface LexResult {
  readonly ok: boolean;
  readonly tokens: List<Token>;
  readonly error: string;
}

function lex(src: string): LexResult {
  const tokens = listNew<Token>();
  const n = src.length;
  let i = 0;
  while (i < n) {
    const c = charCodeAt(src, i);
    if (c === 32 || c === 9 || c === 10 || c === 13) {
      i += 1;
      continue;
    }
    // 行注释 //
    if (c === 47 && i + 1 < n && charCodeAt(src, i + 1) === 47) {
      i += 2;
      while (i < n && charCodeAt(src, i) !== 10) {
        i += 1;
      }
      continue;
    }
    if (isIdentStart(c)) {
      const start = i;
      i += 1;
      while (i < n && isIdentPart(charCodeAt(src, i))) {
        i += 1;
      }
      const w = slice(src, start, i);
      listPush(tokens, { kind: keywordKind(w), text: w });
      continue;
    }
    if (isDigit(c)) {
      const start = i;
      while (i < n && isDigit(charCodeAt(src, i))) {
        i += 1;
      }
      if (i < n && charCodeAt(src, i) === 46) {
        i += 1;
        while (i < n && isDigit(charCodeAt(src, i))) {
          i += 1;
        }
      }
      listPush(tokens, { kind: "number", text: slice(src, start, i) });
      continue;
    }
    if (c === 34) {
      i += 1;
      const start = i;
      while (i < n && charCodeAt(src, i) !== 34) {
        i += 1;
      }
      if (i >= n) {
        return { ok: false, tokens: tokens, error: "unterminated-string" };
      }
      const text = slice(src, start, i);
      i += 1;
      listPush(tokens, { kind: "string", text: text });
      continue;
    }
    if (c === 61 && i + 2 < n && charCodeAt(src, i + 1) === 61 && charCodeAt(src, i + 2) === 61) {
      listPush(tokens, { kind: "eqeq", text: "===" });
      i += 3;
      continue;
    }
    if (c === 33 && i + 2 < n && charCodeAt(src, i + 1) === 61 && charCodeAt(src, i + 2) === 61) {
      listPush(tokens, { kind: "neq", text: "!==" });
      i += 3;
      continue;
    }
    switch (c) {
      case 40:
        listPush(tokens, { kind: "lparen", text: "(" });
        break;
      case 41:
        listPush(tokens, { kind: "rparen", text: ")" });
        break;
      case 123:
        listPush(tokens, { kind: "lbrace", text: "{" });
        break;
      case 125:
        listPush(tokens, { kind: "rbrace", text: "}" });
        break;
      case 44:
        listPush(tokens, { kind: "comma", text: "," });
        break;
      case 59:
        listPush(tokens, { kind: "semi", text: ";" });
        break;
      case 61:
        listPush(tokens, { kind: "eq", text: "=" });
        break;
      case 60:
        listPush(tokens, { kind: "lt", text: "<" });
        break;
      case 62:
        listPush(tokens, { kind: "gt", text: ">" });
        break;
      case 43:
        listPush(tokens, { kind: "plus", text: "+" });
        break;
      case 45:
        listPush(tokens, { kind: "minus", text: "-" });
        break;
      case 42:
        listPush(tokens, { kind: "star", text: "*" });
        break;
      case 47:
        listPush(tokens, { kind: "slash", text: "/" });
        break;
      case 33:
        listPush(tokens, { kind: "bang", text: "!" });
        break;
      default:
        return { ok: false, tokens: tokens, error: `unexpected-char:${c}` };
    }
    i += 1;
  }
  listPush(tokens, { kind: "eof", text: "" });
  return { ok: true, tokens: tokens, error: "" };
}

interface ParseState {
  pos: number;
  error: string;
}

function peek(tokens: List<Token>, st: ParseState): Token {
  return listGet(tokens, st.pos);
}

function nextTok(tokens: List<Token>, st: ParseState): Token {
  const t = listGet(tokens, st.pos);
  if (t.kind !== "eof") {
    st.pos += 1;
  }
  return t;
}

function expect(tokens: List<Token>, st: ParseState, want: TokenKind): Token {
  const t = peek(tokens, st);
  if (t.kind !== want) {
    if (st.error === "") {
      st.error = `expected:${want}:got:${t.kind}`;
    }
    return t;
  }
  return nextTok(tokens, st);
}

function parsePrimary(tokens: List<Token>, st: ParseState): Expr {
  const t = peek(tokens, st);
  switch (t.kind) {
    case "number": {
      nextTok(tokens, st);
      const pn = parseNumber(t.text);
      if (!pn.ok && st.error === "") {
        st.error = `bad-number:${t.text}`;
      }
      return { kind: "num", value: pn.value };
    }
    case "kw_true":
      nextTok(tokens, st);
      return { kind: "bool", value: true };
    case "kw_false":
      nextTok(tokens, st);
      return { kind: "bool", value: false };
    case "string":
      nextTok(tokens, st);
      return { kind: "str", value: t.text };
    case "ident": {
      nextTok(tokens, st);
      if (peek(tokens, st).kind === "lparen") {
        nextTok(tokens, st);
        const callArgs = listNew<Expr>();
        if (peek(tokens, st).kind !== "rparen") {
          while (true) {
            listPush(callArgs, parseExpr(tokens, st));
            if (peek(tokens, st).kind === "comma") {
              nextTok(tokens, st);
              continue;
            }
            break;
          }
        }
        expect(tokens, st, "rparen");
        return { kind: "call", callee: t.text, args: callArgs };
      }
      return { kind: "ident", name: t.text };
    }
    case "lparen": {
      nextTok(tokens, st);
      const inner = parseExpr(tokens, st);
      expect(tokens, st, "rparen");
      return inner;
    }
    default:
      if (st.error === "") {
        st.error = `unexpected-token:${t.kind}`;
      }
      nextTok(tokens, st);
      return { kind: "num", value: 0 };
  }
}

function parseUnary(tokens: List<Token>, st: ParseState): Expr {
  const t = peek(tokens, st);
  if (t.kind === "minus" || t.kind === "bang") {
    nextTok(tokens, st);
    return { kind: "unary", op: t.text, operand: parseUnary(tokens, st) };
  }
  return parsePrimary(tokens, st);
}

function parseMul(tokens: List<Token>, st: ParseState): Expr {
  let left = parseUnary(tokens, st);
  while (peek(tokens, st).kind === "star" || peek(tokens, st).kind === "slash") {
    const op = nextTok(tokens, st).text;
    const right = parseUnary(tokens, st);
    left = { kind: "binary", op: op, left: left, right: right };
  }
  return left;
}

function parseAdd(tokens: List<Token>, st: ParseState): Expr {
  let left = parseMul(tokens, st);
  while (peek(tokens, st).kind === "plus" || peek(tokens, st).kind === "minus") {
    const op = nextTok(tokens, st).text;
    const right = parseMul(tokens, st);
    left = { kind: "binary", op: op, left: left, right: right };
  }
  return left;
}

function parseExpr(tokens: List<Token>, st: ParseState): Expr {
  let left = parseAdd(tokens, st);
  while (true) {
    const k = peek(tokens, st).kind;
    if (k === "eqeq" || k === "neq" || k === "lt" || k === "gt") {
      const op = nextTok(tokens, st).text;
      const right = parseAdd(tokens, st);
      left = { kind: "binary", op: op, left: left, right: right };
      continue;
    }
    break;
  }
  return left;
}

function parseBlock(tokens: List<Token>, st: ParseState): List<Stmt> {
  expect(tokens, st, "lbrace");
  const out = listNew<Stmt>();
  while (peek(tokens, st).kind !== "rbrace" && peek(tokens, st).kind !== "eof" && st.error === "") {
    listPush(out, parseStmt(tokens, st));
  }
  expect(tokens, st, "rbrace");
  return out;
}

function parseStmt(tokens: List<Token>, st: ParseState): Stmt {
  const t = peek(tokens, st);
  switch (t.kind) {
    case "kw_const":
    case "kw_let": {
      nextTok(tokens, st);
      const isConst = t.kind === "kw_const";
      const nameTok = expect(tokens, st, "ident");
      expect(tokens, st, "eq");
      const init = parseExpr(tokens, st);
      expect(tokens, st, "semi");
      return { kind: "var", isConst: isConst, name: nameTok.text, init: init };
    }
    case "kw_return": {
      nextTok(tokens, st);
      const val = parseExpr(tokens, st);
      expect(tokens, st, "semi");
      return { kind: "return", value: val };
    }
    case "kw_if": {
      nextTok(tokens, st);
      expect(tokens, st, "lparen");
      const cond = parseExpr(tokens, st);
      expect(tokens, st, "rparen");
      const thenBody = parseBlock(tokens, st);
      let elseBody = listNew<Stmt>();
      if (peek(tokens, st).kind === "kw_else") {
        nextTok(tokens, st);
        elseBody = parseBlock(tokens, st);
      }
      return { kind: "if", cond: cond, thenBody: thenBody, elseBody: elseBody };
    }
    case "kw_while": {
      nextTok(tokens, st);
      expect(tokens, st, "lparen");
      const cond = parseExpr(tokens, st);
      expect(tokens, st, "rparen");
      const body = parseBlock(tokens, st);
      return { kind: "while", cond: cond, body: body };
    }
    case "kw_function": {
      nextTok(tokens, st);
      const nameTok = expect(tokens, st, "ident");
      expect(tokens, st, "lparen");
      const params = listNew<string>();
      if (peek(tokens, st).kind !== "rparen") {
        while (true) {
          const pt = expect(tokens, st, "ident");
          listPush(params, pt.text);
          if (peek(tokens, st).kind === "comma") {
            nextTok(tokens, st);
            continue;
          }
          break;
        }
      }
      expect(tokens, st, "rparen");
      const body = parseBlock(tokens, st);
      return { kind: "func", name: nameTok.text, params: params, body: body };
    }
    default: {
      if (t.kind === "ident" && st.pos + 1 < listLen(tokens) && listGet(tokens, st.pos + 1).kind === "eq") {
        nextTok(tokens, st);
        nextTok(tokens, st);
        const val = parseExpr(tokens, st);
        expect(tokens, st, "semi");
        return { kind: "assign", name: t.text, value: val };
      }
      const e = parseExpr(tokens, st);
      expect(tokens, st, "semi");
      return { kind: "expr", expr: e };
    }
  }
}

interface ParseProgramResult {
  readonly ok: boolean;
  readonly stmts: List<Stmt>;
  readonly tokenCount: number;
  readonly error: string;
}

function parseProgram(src: string): ParseProgramResult {
  const lx = lex(src);
  if (!lx.ok) {
    return { ok: false, stmts: listNew<Stmt>(), tokenCount: listLen(lx.tokens), error: lx.error };
  }
  const st: ParseState = { pos: 0, error: "" };
  const stmts = listNew<Stmt>();
  while (peek(lx.tokens, st).kind !== "eof" && st.error === "") {
    listPush(stmts, parseStmt(lx.tokens, st));
  }
  return {
    ok: st.error === "",
    stmts: stmts,
    tokenCount: listLen(lx.tokens) - 1,
    error: st.error,
  };
}

function appendIndent(sb: StringBuilder, depth: number): void {
  for (let i = 0; i < depth; i++) {
    sbAppend(sb, "  ");
  }
}

function printExpr(sb: StringBuilder, e: Expr): void {
  switch (e.kind) {
    case "num":
      sbAppend(sb, formatNumber(e.value));
      break;
    case "bool":
      sbAppend(sb, e.value ? "true" : "false");
      break;
    case "str":
      sbAppend(sb, `"${e.value}"`);
      break;
    case "ident":
      sbAppend(sb, e.name);
      break;
    case "unary":
      sbAppend(sb, e.op);
      sbAppend(sb, "(");
      printExpr(sb, e.operand);
      sbAppend(sb, ")");
      break;
    case "binary":
      sbAppend(sb, "(");
      printExpr(sb, e.left);
      sbAppend(sb, ` ${e.op} `);
      printExpr(sb, e.right);
      sbAppend(sb, ")");
      break;
    case "call": {
      sbAppend(sb, `${e.callee}(`);
      const n = listLen(e.args);
      for (let i = 0; i < n; i++) {
        if (i > 0) {
          sbAppend(sb, ", ");
        }
        printExpr(sb, listGet(e.args, i));
      }
      sbAppend(sb, ")");
      break;
    }
  }
}

function printStmts(sb: StringBuilder, stmts: List<Stmt>, depth: number): void {
  const n = listLen(stmts);
  for (let i = 0; i < n; i++) {
    const s = listGet(stmts, i);
    appendIndent(sb, depth);
    switch (s.kind) {
      case "var":
        sbAppend(sb, s.isConst ? "const " : "let ");
        sbAppend(sb, `${s.name} = `);
        printExpr(sb, s.init);
        sbAppend(sb, ";\n");
        break;
      case "assign":
        sbAppend(sb, `${s.name} = `);
        printExpr(sb, s.value);
        sbAppend(sb, ";\n");
        break;
      case "return":
        sbAppend(sb, "return ");
        printExpr(sb, s.value);
        sbAppend(sb, ";\n");
        break;
      case "expr":
        printExpr(sb, s.expr);
        sbAppend(sb, ";\n");
        break;
      case "if":
        sbAppend(sb, "if (");
        printExpr(sb, s.cond);
        sbAppend(sb, ") {\n");
        printStmts(sb, s.thenBody, depth + 1);
        appendIndent(sb, depth);
        sbAppend(sb, "}");
        if (listLen(s.elseBody) > 0) {
          sbAppend(sb, " else {\n");
          printStmts(sb, s.elseBody, depth + 1);
          appendIndent(sb, depth);
          sbAppend(sb, "}");
        }
        sbAppend(sb, "\n");
        break;
      case "while":
        sbAppend(sb, "while (");
        printExpr(sb, s.cond);
        sbAppend(sb, ") {\n");
        printStmts(sb, s.body, depth + 1);
        appendIndent(sb, depth);
        sbAppend(sb, "}\n");
        break;
      case "func": {
        sbAppend(sb, `function ${s.name}(`);
        const pn = listLen(s.params);
        for (let j = 0; j < pn; j++) {
          if (j > 0) {
            sbAppend(sb, ", ");
          }
          sbAppend(sb, listGet(s.params, j));
        }
        sbAppend(sb, ") {\n");
        printStmts(sb, s.body, depth + 1);
        appendIndent(sb, depth);
        sbAppend(sb, "}\n");
        break;
      }
    }
  }
}

function exprToJson(e: Expr): JsonValue {
  const m = mapNew<string, JsonValue>();
  mapSet(m, "kind", jsonString(e.kind));
  switch (e.kind) {
    case "num":
      mapSet(m, "value", jsonNumber(e.value));
      break;
    case "bool":
      mapSet(m, "value", jsonBool(e.value));
      break;
    case "str":
      mapSet(m, "value", jsonString(e.value));
      break;
    case "ident":
      mapSet(m, "name", jsonString(e.name));
      break;
    case "unary":
      mapSet(m, "op", jsonString(e.op));
      mapSet(m, "operand", exprToJson(e.operand));
      break;
    case "binary":
      mapSet(m, "op", jsonString(e.op));
      mapSet(m, "left", exprToJson(e.left));
      mapSet(m, "right", exprToJson(e.right));
      break;
    case "call": {
      mapSet(m, "callee", jsonString(e.callee));
      const xs = listNew<JsonValue>();
      const n = listLen(e.args);
      for (let i = 0; i < n; i++) {
        listPush(xs, exprToJson(listGet(e.args, i)));
      }
      mapSet(m, "args", jsonArray(xs));
      break;
    }
  }
  return jsonObject(m);
}

function stmtsToJson(stmts: List<Stmt>): JsonValue {
  const arr = listNew<JsonValue>();
  const n = listLen(stmts);
  for (let i = 0; i < n; i++) {
    const s = listGet(stmts, i);
    const m = mapNew<string, JsonValue>();
    mapSet(m, "kind", jsonString(s.kind));
    switch (s.kind) {
      case "var":
        mapSet(m, "isConst", jsonBool(s.isConst));
        mapSet(m, "name", jsonString(s.name));
        mapSet(m, "init", exprToJson(s.init));
        break;
      case "assign":
        mapSet(m, "name", jsonString(s.name));
        mapSet(m, "value", exprToJson(s.value));
        break;
      case "return":
        mapSet(m, "value", exprToJson(s.value));
        break;
      case "expr":
        mapSet(m, "expr", exprToJson(s.expr));
        break;
      case "if":
        mapSet(m, "cond", exprToJson(s.cond));
        mapSet(m, "thenBody", stmtsToJson(s.thenBody));
        mapSet(m, "elseBody", stmtsToJson(s.elseBody));
        break;
      case "while":
        mapSet(m, "cond", exprToJson(s.cond));
        mapSet(m, "body", stmtsToJson(s.body));
        break;
      case "func": {
        mapSet(m, "name", jsonString(s.name));
        const ps = listNew<JsonValue>();
        const pn = listLen(s.params);
        for (let j = 0; j < pn; j++) {
          listPush(ps, jsonString(listGet(s.params, j)));
        }
        mapSet(m, "params", jsonArray(ps));
        mapSet(m, "body", stmtsToJson(s.body));
        break;
      }
    }
    listPush(arr, jsonObject(m));
  }
  return jsonArray(arr);
}

function run(): void {
  const argv = args();
  let src = "";
  if (argv.length > 0) {
    const f = readTextFile(argv[0]);
    if (!f.ok) {
      const m = mapNew<string, JsonValue>();
      mapSet(m, "ok", jsonBool(false));
      mapSet(m, "error", jsonString(`read-failed:${f.code}`));
      const s = stringifyJson(jsonObject(m));
      if (s.ok) {
        writeStdoutLine(s.value);
      }
      return;
    }
    src = f.value;
  } else {
    const inp = readStdinAll();
    src = inp.ok ? inp.value : "";
  }

  const p1 = parseProgram(src);
  if (!p1.ok) {
    const m = mapNew<string, JsonValue>();
    mapSet(m, "ok", jsonBool(false));
    mapSet(m, "idempotent", jsonBool(false));
    mapSet(m, "tokenCount", jsonNumber(p1.tokenCount));
    mapSet(m, "stmtCount", jsonNumber(0));
    mapSet(m, "astSha256", jsonString(""));
    mapSet(m, "prettySha256", jsonString(""));
    mapSet(m, "error", jsonString(p1.error));
    const s = stringifyJson(jsonObject(m));
    if (s.ok) {
      writeStdoutLine(s.value);
    }
    return;
  }

  const sb = sbNew();
  printStmts(sb, p1.stmts, 0);
  const pretty = sbToString(sb);
  const ast1 = stringifyJson(stmtsToJson(p1.stmts));
  const p2 = parseProgram(pretty);
  const ast2 = p2.ok ? stringifyJson(stmtsToJson(p2.stmts)) : ast1;
  const idempotent = p2.ok && ast1.ok && ast2.ok && ast1.value === ast2.value;

  const out = mapNew<string, JsonValue>();
  mapSet(out, "ok", jsonBool(true));
  mapSet(out, "idempotent", jsonBool(idempotent));
  mapSet(out, "tokenCount", jsonNumber(p1.tokenCount));
  mapSet(out, "stmtCount", jsonNumber(listLen(p1.stmts)));
  mapSet(out, "astSha256", jsonString(ast1.ok ? sha256StringHex(ast1.value) : ""));
  mapSet(out, "prettySha256", jsonString(sha256StringHex(pretty)));
  mapSet(out, "error", jsonString(""));
  const res = stringifyJson(jsonObject(out));
  if (res.ok) {
    writeStdoutLine(res.value);
  }
}

run();
