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
  type Map,
  mapNew,
  mapSet,
  mapHas,
  mapGet,
} from "@tynel/collections";
import {
  type StringBuilder,
  sbNew,
  sbAppend,
  sbToString,
  charCodeAt,
  slice,
  parseNumber,
} from "@tynel/text";
import { readTextFile } from "@tynel/fs";
import { readStdinAll, writeStdoutLine } from "@tynel/io";
import { args } from "@tynel/process";

// NIR Schema 6 内置类型 ID
const TYPE_NUMBER = 1;
const TYPE_BOOL = 2;
const TYPE_VOID = 3;
const TYPE_STRING = 4;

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
  | "kw_break"
  | "kw_continue"
  | "kw_true"
  | "kw_false"
  | "lparen"
  | "rparen"
  | "lbrace"
  | "rbrace"
  | "comma"
  | "colon"
  | "dot"
  | "semi"
  | "eq"
  | "eqeq"
  | "neq"
  | "lt"
  | "le"
  | "gt"
  | "ge"
  | "plus"
  | "minus"
  | "star"
  | "slash"
  | "percent"
  | "bang";

interface Token {
  readonly kind: TokenKind;
  readonly text: string;
}

interface ParamDecl {
  readonly name: string;
  readonly typeId: number;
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
  | { readonly kind: "var"; readonly isConst: boolean; readonly name: string; readonly typeId: number; readonly init: Expr }
  | { readonly kind: "assign"; readonly name: string; readonly value: Expr }
  | { readonly kind: "return"; readonly hasValue: boolean; readonly value: Expr }
  | { readonly kind: "print"; readonly value: Expr }
  | { readonly kind: "expr"; readonly expr: Expr }
  | { readonly kind: "if"; readonly cond: Expr; readonly thenBody: List<Stmt>; readonly elseBody: List<Stmt> }
  | { readonly kind: "while"; readonly cond: Expr; readonly body: List<Stmt> }
  | { readonly kind: "break" }
  | { readonly kind: "continue" }
  | { readonly kind: "func"; readonly name: string; readonly params: List<ParamDecl>; readonly resultType: number; readonly body: List<Stmt> };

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
    case "break":
      return "kw_break";
    case "continue":
      return "kw_continue";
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
    if (c === 60 && i + 1 < n && charCodeAt(src, i + 1) === 61) {
      listPush(tokens, { kind: "le", text: "<=" });
      i += 2;
      continue;
    }
    if (c === 62 && i + 1 < n && charCodeAt(src, i + 1) === 61) {
      listPush(tokens, { kind: "ge", text: ">=" });
      i += 2;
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
      case 58:
        listPush(tokens, { kind: "colon", text: ":" });
        break;
      case 46:
        listPush(tokens, { kind: "dot", text: "." });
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
      case 37:
        listPush(tokens, { kind: "percent", text: "%" });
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

function parseTypeName(tokens: List<Token>, st: ParseState): number {
  const t = expect(tokens, st, "ident");
  switch (t.text) {
    case "number":
      return TYPE_NUMBER;
    case "boolean":
      return TYPE_BOOL;
    case "string":
      return TYPE_STRING;
    case "void":
      return TYPE_VOID;
    default:
      if (st.error === "") {
        st.error = `unknown-type:${t.text}`;
      }
      return TYPE_NUMBER;
  }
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
  while (
    peek(tokens, st).kind === "star" ||
    peek(tokens, st).kind === "slash" ||
    peek(tokens, st).kind === "percent"
  ) {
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
    if (k === "eqeq" || k === "neq" || k === "lt" || k === "le" || k === "gt" || k === "ge") {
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
      let typeId = 0;
      if (peek(tokens, st).kind === "colon") {
        nextTok(tokens, st);
        typeId = parseTypeName(tokens, st);
      }
      expect(tokens, st, "eq");
      const init = parseExpr(tokens, st);
      expect(tokens, st, "semi");
      return { kind: "var", isConst: isConst, name: nameTok.text, typeId: typeId, init: init };
    }
    case "kw_return": {
      nextTok(tokens, st);
      if (peek(tokens, st).kind === "semi") {
        nextTok(tokens, st);
        return { kind: "return", hasValue: false, value: { kind: "num", value: 0 } };
      }
      const val = parseExpr(tokens, st);
      expect(tokens, st, "semi");
      return { kind: "return", hasValue: true, value: val };
    }
    case "kw_break": {
      nextTok(tokens, st);
      expect(tokens, st, "semi");
      return { kind: "break" };
    }
    case "kw_continue": {
      nextTok(tokens, st);
      expect(tokens, st, "semi");
      return { kind: "continue" };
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
      const params = listNew<ParamDecl>();
      if (peek(tokens, st).kind !== "rparen") {
        while (true) {
          const pt = expect(tokens, st, "ident");
          let pType = TYPE_NUMBER;
          if (peek(tokens, st).kind === "colon") {
            nextTok(tokens, st);
            pType = parseTypeName(tokens, st);
          }
          listPush(params, { name: pt.text, typeId: pType });
          if (peek(tokens, st).kind === "comma") {
            nextTok(tokens, st);
            continue;
          }
          break;
        }
      }
      expect(tokens, st, "rparen");
      let resType = TYPE_NUMBER;
      if (peek(tokens, st).kind === "colon") {
        nextTok(tokens, st);
        resType = parseTypeName(tokens, st);
      }
      const body = parseBlock(tokens, st);
      return { kind: "func", name: nameTok.text, params: params, resultType: resType, body: body };
    }
    default: {
      // console.log(expr);
      if (
        t.kind === "ident" &&
        t.text === "console" &&
        st.pos + 3 < listLen(tokens) &&
        listGet(tokens, st.pos + 1).kind === "dot" &&
        listGet(tokens, st.pos + 2).kind === "ident" &&
        listGet(tokens, st.pos + 2).text === "log" &&
        listGet(tokens, st.pos + 3).kind === "lparen"
      ) {
        nextTok(tokens, st);
        nextTok(tokens, st);
        nextTok(tokens, st);
        nextTok(tokens, st);
        const val = parseExpr(tokens, st);
        expect(tokens, st, "rparen");
        expect(tokens, st, "semi");
        return { kind: "print", value: val };
      }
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

// IEEE 754 binary64 位模式 16 位十六进制编码（覆盖 0、负零、正负整数与有限小数）
function hexDigit(n: number): string {
  const digits = "0123456789abcdef";
  return slice(digits, n, n + 1);
}

function u32ToHex8(u: number): string {
  const sb = sbNew();
  let rem = u;
  const nibbles: number[] = [0, 0, 0, 0, 0, 0, 0, 0];
  let idx = 7;
  while (idx >= 0) {
    const q = (rem - (rem % 16)) / 16;
    nibbles[idx] = rem - q * 16;
    rem = q;
    idx -= 1;
  }
  for (let i = 0; i < 8; i++) {
    sbAppend(sb, hexDigit(nibbles[i]));
  }
  return sbToString(sb);
}

function float64BitsHex(v: number): string {
  if (v === 0) {
    if (1 / v < 0) {
      return "0x8000000000000000";
    }
    return "0x0000000000000000";
  }
  let sign = 0;
  let abs = v;
  if (abs < 0) {
    sign = 1;
    abs = -abs;
  }
  let exp = 0;
  let norm = abs;
  while (norm >= 2) {
    norm = norm / 2;
    exp += 1;
  }
  while (norm < 1) {
    norm = norm * 2;
    exp -= 1;
  }
  const biasedExp = exp + 1023;
  // 提取 52 位尾数：高 20 位 + 低 32 位
  const frac = norm - 1;
  const hiScale = frac * 1048576; // 2^20
  const hiMant = hiScale - (hiScale % 1);
  const loScale = (hiScale - hiMant) * 4294967296; // 2^32
  let loMant = loScale - (loScale % 1);
  if (loScale - loMant >= 0.5) {
    loMant += 1;
  }
  let hiWord = sign * 2147483648 + biasedExp * 1048576 + hiMant;
  if (loMant >= 4294967296) {
    loMant = 0;
    hiWord += 1;
  }
  return "0x" + u32ToHex8(hiWord) + u32ToHex8(loMant);
}

interface LowerCtx {
  readonly funcSigs: Map<string, number>;
  readonly funcArity: Map<string, number>;
  readonly params: Map<string, number>;
  readonly locals: Map<string, number>;
  readonly loopStack: List<number>;
  nextLoopId: number;
  error: string;
}

function inferExprType(ctx: LowerCtx, e: Expr): number {
  switch (e.kind) {
    case "num":
      return TYPE_NUMBER;
    case "bool":
      return TYPE_BOOL;
    case "str":
      return TYPE_STRING;
    case "ident":
      if (mapHas(ctx.params, e.name)) {
        const pt = mapGet(ctx.params, e.name);
        return pt !== undefined ? pt : TYPE_NUMBER;
      }
      if (mapHas(ctx.locals, e.name)) {
        const lt = mapGet(ctx.locals, e.name);
        return lt !== undefined ? lt : TYPE_NUMBER;
      }
      return TYPE_NUMBER;
    case "unary":
      return e.op === "!" ? TYPE_BOOL : TYPE_NUMBER;
    case "binary":
      if (e.op === "===" || e.op === "!==" || e.op === "<" || e.op === "<=" || e.op === ">" || e.op === ">=") {
        return TYPE_BOOL;
      }
      if (e.op === "+" && (inferExprType(ctx, e.left) === TYPE_STRING || inferExprType(ctx, e.right) === TYPE_STRING)) {
        return TYPE_STRING;
      }
      return TYPE_NUMBER;
    case "call": {
      const rt = mapGet(ctx.funcSigs, e.callee);
      return rt !== undefined ? rt : TYPE_NUMBER;
    }
  }
}

function lowerExpr(ctx: LowerCtx, e: Expr): JsonValue {
  const m = mapNew<string, JsonValue>();
  switch (e.kind) {
    case "num":
      mapSet(m, "op", jsonString("number"));
      mapSet(m, "bits", jsonString(float64BitsHex(e.value)));
      return jsonObject(m);
    case "bool":
      mapSet(m, "op", jsonString("bool"));
      mapSet(m, "value", jsonBool(e.value));
      return jsonObject(m);
    case "str":
      mapSet(m, "op", jsonString("string"));
      mapSet(m, "value", jsonString(e.value));
      return jsonObject(m);
    case "ident":
      if (mapHas(ctx.params, e.name)) {
        mapSet(m, "op", jsonString("param"));
        mapSet(m, "name", jsonString(e.name));
        return jsonObject(m);
      }
      if (mapHas(ctx.locals, e.name)) {
        mapSet(m, "op", jsonString("local"));
        mapSet(m, "name", jsonString(e.name));
        return jsonObject(m);
      }
      if (ctx.error === "") {
        ctx.error = `undefined-ident:${e.name}`;
      }
      mapSet(m, "op", jsonString("local"));
      mapSet(m, "name", jsonString(e.name));
      return jsonObject(m);
    case "unary":
      if (e.op === "!") {
        mapSet(m, "op", jsonString("not"));
        mapSet(m, "operand", lowerExpr(ctx, e.operand));
        return jsonObject(m);
      }
      mapSet(m, "op", jsonString("unary"));
      mapSet(m, "operator", jsonString(e.op));
      mapSet(m, "operand", lowerExpr(ctx, e.operand));
      return jsonObject(m);
    case "binary": {
      if (e.op === "===" || e.op === "!==" || e.op === "<" || e.op === "<=" || e.op === ">" || e.op === ">=") {
        mapSet(m, "op", jsonString("compare"));
        mapSet(m, "operator", jsonString(e.op));
        mapSet(m, "left", lowerExpr(ctx, e.left));
        mapSet(m, "right", lowerExpr(ctx, e.right));
        return jsonObject(m);
      }
      if (e.op === "+" && inferExprType(ctx, e.left) === TYPE_STRING) {
        mapSet(m, "op", jsonString("concat"));
        mapSet(m, "left", lowerExpr(ctx, e.left));
        mapSet(m, "right", lowerExpr(ctx, e.right));
        return jsonObject(m);
      }
      mapSet(m, "op", jsonString("binary"));
      mapSet(m, "operator", jsonString(e.op));
      mapSet(m, "left", lowerExpr(ctx, e.left));
      mapSet(m, "right", lowerExpr(ctx, e.right));
      return jsonObject(m);
    }
    case "call": {
      if (!mapHas(ctx.funcSigs, e.callee) && ctx.error === "") {
        ctx.error = `undefined-func:${e.callee}`;
      }
      const wantArity = mapGet(ctx.funcArity, e.callee);
      if (wantArity !== undefined && wantArity !== listLen(e.args) && ctx.error === "") {
        ctx.error = `arity-mismatch:${e.callee}`;
      }
      mapSet(m, "op", jsonString("call"));
      mapSet(m, "function", jsonString(e.callee));
      const argsJson = listNew<JsonValue>();
      const n = listLen(e.args);
      for (let i = 0; i < n; i++) {
        listPush(argsJson, lowerExpr(ctx, listGet(e.args, i)));
      }
      mapSet(m, "args", jsonArray(argsJson));
      return jsonObject(m);
    }
  }
}

function lowerStmts(ctx: LowerCtx, stmts: List<Stmt>): List<JsonValue> {
  const out = listNew<JsonValue>();
  const n = listLen(stmts);
  for (let i = 0; i < n; i++) {
    const s = listGet(stmts, i);
    const m = mapNew<string, JsonValue>();
    switch (s.kind) {
      case "var": {
        const valJson = lowerExpr(ctx, s.init);
        const inferred = s.typeId !== 0 ? s.typeId : inferExprType(ctx, s.init);
        mapSet(ctx.locals, s.name, inferred);
        mapSet(m, "op", jsonString("let"));
        mapSet(m, "name", jsonString(s.name));
        if (!s.isConst) {
          mapSet(m, "mutable", jsonBool(true));
        }
        mapSet(m, "value", valJson);
        listPush(out, jsonObject(m));
        break;
      }
      case "assign": {
        if (!mapHas(ctx.locals, s.name) && ctx.error === "") {
          ctx.error = `assign-undefined:${s.name}`;
        }
        mapSet(m, "op", jsonString("set"));
        mapSet(m, "name", jsonString(s.name));
        mapSet(m, "value", lowerExpr(ctx, s.value));
        listPush(out, jsonObject(m));
        break;
      }
      case "return": {
        mapSet(m, "op", jsonString("return"));
        if (s.hasValue) {
          mapSet(m, "value", lowerExpr(ctx, s.value));
        }
        listPush(out, jsonObject(m));
        break;
      }
      case "print": {
        mapSet(m, "op", jsonString("print"));
        mapSet(m, "value", lowerExpr(ctx, s.value));
        listPush(out, jsonObject(m));
        break;
      }
      case "expr": {
        mapSet(m, "op", jsonString("discard"));
        mapSet(m, "value", lowerExpr(ctx, s.expr));
        listPush(out, jsonObject(m));
        break;
      }
      case "if": {
        mapSet(m, "op", jsonString("if"));
        mapSet(m, "cond", lowerExpr(ctx, s.cond));
        mapSet(m, "then", jsonArray(lowerStmts(ctx, s.thenBody)));
        if (listLen(s.elseBody) > 0) {
          mapSet(m, "else", jsonArray(lowerStmts(ctx, s.elseBody)));
        }
        listPush(out, jsonObject(m));
        break;
      }
      case "while": {
        const lid = ctx.nextLoopId;
        ctx.nextLoopId += 1;
        listPush(ctx.loopStack, lid);
        mapSet(m, "op", jsonString("while"));
        mapSet(m, "id", jsonNumber(lid));
        mapSet(m, "cond", lowerExpr(ctx, s.cond));
        mapSet(m, "body", jsonArray(lowerStmts(ctx, s.body)));
        listPush(out, jsonObject(m));
        break;
      }
      case "break": {
        const depth = listLen(ctx.loopStack);
        if (depth === 0 && ctx.error === "") {
          ctx.error = "break-outside-loop";
        }
        const target = depth > 0 ? listGet(ctx.loopStack, depth - 1) : 1;
        mapSet(m, "op", jsonString("break"));
        mapSet(m, "target", jsonNumber(target));
        listPush(out, jsonObject(m));
        break;
      }
      case "continue": {
        const depth = listLen(ctx.loopStack);
        if (depth === 0 && ctx.error === "") {
          ctx.error = "continue-outside-loop";
        }
        const target = depth > 0 ? listGet(ctx.loopStack, depth - 1) : 1;
        mapSet(m, "op", jsonString("continue"));
        mapSet(m, "target", jsonNumber(target));
        listPush(out, jsonObject(m));
        break;
      }
      case "func":
        break;
    }
  }
  return out;
}

function compileToNIR(src: string): string {
  const lx = lex(src);
  if (!lx.ok) {
    throw new SyntaxError(`stage1-lex:${lx.error}`);
  }
  const pst: ParseState = { pos: 0, error: "" };
  const topStmts = listNew<Stmt>();
  while (peek(lx.tokens, pst).kind !== "eof" && pst.error === "") {
    listPush(topStmts, parseStmt(lx.tokens, pst));
  }
  if (pst.error !== "") {
    throw new SyntaxError(`stage1-parse:${pst.error}`);
  }

  const funcSigs = mapNew<string, number>();
  const funcArity = mapNew<string, number>();
  const userFuncs = listNew<Stmt>();
  const mainStmts = listNew<Stmt>();
  const n = listLen(topStmts);
  for (let i = 0; i < n; i++) {
    const st = listGet(topStmts, i);
    if (st.kind === "func") {
      if (mapHas(funcSigs, st.name)) {
        throw new Error(`stage1-sema:duplicate-func:${st.name}`);
      }
      mapSet(funcSigs, st.name, st.resultType);
      mapSet(funcArity, st.name, listLen(st.params));
      listPush(userFuncs, st);
    } else {
      listPush(mainStmts, st);
    }
  }

  const nirFuncs = listNew<JsonValue>();
  const fnCount = listLen(userFuncs);
  let nextLoop = 1;
  for (let i = 0; i < fnCount; i++) {
    const f = listGet(userFuncs, i);
    if (f.kind !== "func") {
      continue;
    }
    const pMap = mapNew<string, number>();
    const paramsJson = listNew<JsonValue>();
    const pn = listLen(f.params);
    for (let j = 0; j < pn; j++) {
      const p = listGet(f.params, j);
      mapSet(pMap, p.name, p.typeId);
      const pm = mapNew<string, JsonValue>();
      mapSet(pm, "name", jsonString(p.name));
      mapSet(pm, "type", jsonNumber(p.typeId));
      listPush(paramsJson, jsonObject(pm));
    }
    const ctx: LowerCtx = {
      funcSigs: funcSigs,
      funcArity: funcArity,
      params: pMap,
      locals: mapNew<string, number>(),
      loopStack: listNew<number>(),
      nextLoopId: nextLoop,
      error: "",
    };
    const bodyJson = lowerStmts(ctx, f.body);
    if (ctx.error !== "") {
      throw new Error(`stage1-sema:${ctx.error}`);
    }
    nextLoop = ctx.nextLoopId;
    if (f.resultType === TYPE_VOID) {
      const retStmt = mapNew<string, JsonValue>();
      mapSet(retStmt, "op", jsonString("return"));
      listPush(bodyJson, jsonObject(retStmt));
    }
    const fm = mapNew<string, JsonValue>();
    mapSet(fm, "name", jsonString(f.name));
    mapSet(fm, "params", jsonArray(paramsJson));
    mapSet(fm, "result", jsonNumber(f.resultType));
    mapSet(fm, "body", jsonArray(bodyJson));
    listPush(nirFuncs, jsonObject(fm));
  }

  // 构建入口函数 main
  const mainCtx: LowerCtx = {
    funcSigs: funcSigs,
    funcArity: funcArity,
    params: mapNew<string, number>(),
    locals: mapNew<string, number>(),
    loopStack: listNew<number>(),
    nextLoopId: nextLoop,
    error: "",
  };
  const mainBody = lowerStmts(mainCtx, mainStmts);
  if (mainCtx.error !== "") {
    throw new Error(`stage1-sema:${mainCtx.error}`);
  }
  const finalRet = mapNew<string, JsonValue>();
  mapSet(finalRet, "op", jsonString("return"));
  listPush(mainBody, jsonObject(finalRet));

  const mainFn = mapNew<string, JsonValue>();
  mapSet(mainFn, "name", jsonString("main"));
  mapSet(mainFn, "params", jsonArray(listNew<JsonValue>()));
  mapSet(mainFn, "result", jsonNumber(TYPE_VOID));
  mapSet(mainFn, "body", jsonArray(mainBody));
  listPush(nirFuncs, jsonObject(mainFn));

  const mod = mapNew<string, JsonValue>();
  mapSet(mod, "schemaVersion", jsonNumber(6));
  mapSet(mod, "types", jsonArray(listNew<JsonValue>()));
  mapSet(mod, "entry", jsonString("main"));
  mapSet(mod, "functions", jsonArray(nirFuncs));

  const encoded = stringifyJson(jsonObject(mod));
  if (!encoded.ok) {
    throw new Error("stage1-encode-failed");
  }
  return encoded.value;
}

function run(): void {
  const argv = args();
  let src = "";
  if (argv.length > 0) {
    const f = readTextFile(argv[0]);
    if (!f.ok) {
      throw new Error(`stage1-read-failed:${f.code}`);
    }
    src = f.value;
  } else {
    const inp = readStdinAll();
    src = inp.ok ? inp.value : "";
  }
  const nirJson = compileToNIR(src);
  writeStdoutLine(nirJson);
}

run();
