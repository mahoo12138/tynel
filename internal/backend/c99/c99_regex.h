#ifndef TYNEL_C99_REGEX_H
#define TYNEL_C99_REGEX_H

/* ------------------------------------------------------------------ */
/* @tynel/regex: Zero-dependency ISO C99 Linear-Time PikeVM NFA       */
/* Supports RE2 syntax subset, (?ims) flags, UTF-16 code-unit offsets */
/* ------------------------------------------------------------------ */

#define TYNEL_RE_MAX_CAPS 32
#define TYNEL_RE_MAX_SLOTS (TYNEL_RE_MAX_CAPS * 2)
#define TYNEL_RE_MAX_DEPTH 128

enum {
  TYNEL_RE_OP_CHAR = 1,
  TYNEL_RE_OP_ANY,
  TYNEL_RE_OP_CLASS,
  TYNEL_RE_OP_ASSERT,
  TYNEL_RE_OP_SPLIT,
  TYNEL_RE_OP_JMP,
  TYNEL_RE_OP_SAVE,
  TYNEL_RE_OP_MATCH
};

enum {
  TYNEL_RE_ASSERT_BOL = 1,
  TYNEL_RE_ASSERT_EOL,
  TYNEL_RE_ASSERT_BOT,
  TYNEL_RE_ASSERT_EOT,
  TYNEL_RE_ASSERT_WORD_B,
  TYNEL_RE_ASSERT_NON_WORD_B
};

enum {
  TYNEL_RE_FLAG_ICASE = 1,
  TYNEL_RE_FLAG_MULTILINE = 2,
  TYNEL_RE_FLAG_DOTALL = 4
};

typedef struct TynelReRange {
  uint32_t lo;
  uint32_t hi;
} TynelReRange;

typedef struct TynelReClass {
  TynelReRange* ranges;
  int32_t count;
  int32_t cap;
  uint8_t negated;
  uint8_t icase;
} TynelReClass;

typedef struct TynelReInst {
  int32_t op;
  uint32_t ch;
  int32_t class_idx;
  int32_t arg;
  int32_t out1;
  int32_t out2;
  uint8_t flags;
} TynelReInst;

typedef struct TynelReProg {
  TynelReInst* insts;
  int32_t ninst;
  int32_t cap_inst;
  TynelReClass* classes;
  int32_t nclass;
  int32_t cap_class;
  int32_t ngroups; /* total groups including group 0 */
} TynelReProg;

static uint32_t tynel_re_fold_ascii(uint32_t c) {
  if (c >= 'A' && c <= 'Z') return c + ('a' - 'A');
  return c;
}

static int tynel_re_is_word(uint32_t c) {
  return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
         (c >= '0' && c <= '9') || c == '_';
}

static void tynel_re_prog_free(TynelReProg* p) {
  if (!p) return;
  for (int32_t i = 0; i < p->nclass; i++) {
    free(p->classes[i].ranges);
  }
  free(p->classes);
  free(p->insts);
  free(p);
}

static int32_t tynel_re_emit(TynelReProg* p, TynelReInst inst) {
  if (p->ninst >= p->cap_inst) {
    int32_t nc = p->cap_inst ? p->cap_inst * 2 : 32;
    TynelReInst* ni = (TynelReInst*)realloc(p->insts, (size_t)nc * sizeof(TynelReInst));
    if (!ni) tynel_data_error();
    p->insts = ni;
    p->cap_inst = nc;
  }
  int32_t idx = p->ninst++;
  p->insts[idx] = inst;
  return idx;
}

static int32_t tynel_re_add_class(TynelReProg* p, TynelReClass cls) {
  if (p->nclass >= p->cap_class) {
    int32_t nc = p->cap_class ? p->cap_class * 2 : 8;
    TynelReClass* nc_arr = (TynelReClass*)realloc(p->classes, (size_t)nc * sizeof(TynelReClass));
    if (!nc_arr) tynel_data_error();
    p->classes = nc_arr;
    p->cap_class = nc;
  }
  int32_t idx = p->nclass++;
  p->classes[idx] = cls;
  return idx;
}

static void tynel_re_cls_push(TynelReClass* cls, uint32_t lo, uint32_t hi) {
  if (cls->count >= cls->cap) {
    int32_t nc = cls->cap ? cls->cap * 2 : 8;
    TynelReRange* nr = (TynelReRange*)realloc(cls->ranges, (size_t)nc * sizeof(TynelReRange));
    if (!nr) tynel_data_error();
    cls->ranges = nr;
    cls->cap = nc;
  }
  cls->ranges[cls->count].lo = lo;
  cls->ranges[cls->count].hi = hi;
  cls->count++;
}

static void tynel_re_cls_add_builtin(TynelReClass* cls, uint32_t esc) {
  switch (esc) {
    case 'd':
      tynel_re_cls_push(cls, '0', '9');
      break;
    case 'D':
      tynel_re_cls_push(cls, 0, '0' - 1);
      tynel_re_cls_push(cls, '9' + 1, 0x10FFFFu);
      break;
    case 'w':
      tynel_re_cls_push(cls, '0', '9');
      tynel_re_cls_push(cls, 'A', 'Z');
      tynel_re_cls_push(cls, '_', '_');
      tynel_re_cls_push(cls, 'a', 'z');
      break;
    case 'W':
      tynel_re_cls_push(cls, 0, '0' - 1);
      tynel_re_cls_push(cls, '9' + 1, 'A' - 1);
      tynel_re_cls_push(cls, 'Z' + 1, '_' - 1);
      tynel_re_cls_push(cls, '_' + 1, 'a' - 1);
      tynel_re_cls_push(cls, 'z' + 1, 0x10FFFFu);
      break;
    case 's':
      tynel_re_cls_push(cls, '\t', '\r'); /* \t \n \v \f \r */
      tynel_re_cls_push(cls, ' ', ' ');
      break;
    case 'S':
      tynel_re_cls_push(cls, 0, '\t' - 1);
      tynel_re_cls_push(cls, '\r' + 1, ' ' - 1);
      tynel_re_cls_push(cls, ' ' + 1, 0x10FFFFu);
      break;
    default:
      break;
  }
}

static int tynel_re_class_match(const TynelReClass* cls, uint32_t ch) {
  uint32_t cf = cls->icase ? tynel_re_fold_ascii(ch) : ch;
  int hit = 0;
  for (int32_t i = 0; i < cls->count; i++) {
    uint32_t lo = cls->ranges[i].lo;
    uint32_t hi = cls->ranges[i].hi;
    if (ch >= lo && ch <= hi) {
      hit = 1;
      break;
    }
    if (cls->icase) {
      uint32_t lof = tynel_re_fold_ascii(lo);
      uint32_t hif = tynel_re_fold_ascii(hi);
      if (lof <= hif && cf >= lof && cf <= hif) {
        hit = 1;
        break;
      }
      if (lo <= 'Z' && hi >= 'A') {
        uint32_t a = lo < 'A' ? 'A' : lo;
        uint32_t b = hi > 'Z' ? 'Z' : hi;
        if (cf >= a + 32u && cf <= b + 32u) { hit = 1; break; }
      }
      if (lo <= 'z' && hi >= 'a') {
        uint32_t a = lo < 'a' ? 'a' : lo;
        uint32_t b = hi > 'z' ? 'z' : hi;
        if (cf >= a && cf <= b) { hit = 1; break; }
      }
    }
  }
  return cls->negated ? !hit : hit;
}

/* Unpack UTF-16 TynelString to codepoints + UTF-16 offset map */
static void tynel_re_unpack_u16(TynelString s, uint32_t** out_cp, int32_t** out_off, int32_t* out_len) {
  uint32_t* cp = (uint32_t*)malloc((size_t)(s.length + 1) * sizeof(uint32_t));
  int32_t* off = (int32_t*)malloc((size_t)(s.length + 1) * sizeof(int32_t));
  if (!cp || !off) tynel_data_error();
  int32_t n = 0;
  for (int32_t i = 0; i < s.length; ) {
    off[n] = i;
    uint32_t c = s.data[i++];
    if (c >= 0xD800u && c <= 0xDBFFu && i < s.length) {
      uint32_t lo = s.data[i];
      if (lo >= 0xDC00u && lo <= 0xDFFFu) {
        c = 0x10000u + (((c - 0xD800u) << 10) | (lo - 0xDC00u));
        i++;
      }
    }
    cp[n++] = c;
  }
  off[n] = s.length;
  cp[n] = 0;
  *out_cp = cp;
  *out_off = off;
  *out_len = n;
}

/* AST nodes for recursive descent RE2 compiler */
enum {
  TYNEL_RE_AST_EMPTY = 1,
  TYNEL_RE_AST_CHAR,
  TYNEL_RE_AST_ANY,
  TYNEL_RE_AST_CLASS,
  TYNEL_RE_AST_ASSERT,
  TYNEL_RE_AST_CONCAT,
  TYNEL_RE_AST_ALT,
  TYNEL_RE_AST_REPEAT,
  TYNEL_RE_AST_CAPTURE
};

typedef struct TynelReNode TynelReNode;
struct TynelReNode {
  int32_t kind;
  uint32_t ch;
  int32_t class_idx;
  int32_t arg;
  uint8_t flags;
  int32_t min_rep;
  int32_t max_rep; /* -1 = unbounded */
  uint8_t lazy;
  TynelReNode* left;
  TynelReNode* right;
};

typedef struct TynelReParser {
  const uint32_t* cp;
  int32_t len;
  int32_t pos;
  uint8_t flags;
  int32_t ngroups;
  int32_t depth;
  TynelReProg* prog;
  const char* err;
  TynelReNode** allocs;
  int32_t nalloc;
  int32_t cap_alloc;
} TynelReParser;

static TynelReNode* tynel_re_node_new(TynelReParser* p, int32_t kind) {
  TynelReNode* n = (TynelReNode*)calloc(1, sizeof(TynelReNode));
  if (!n) tynel_data_error();
  n->kind = kind;
  if (p->nalloc >= p->cap_alloc) {
    int32_t nc = p->cap_alloc ? p->cap_alloc * 2 : 32;
    TynelReNode** na = (TynelReNode**)realloc(p->allocs, (size_t)nc * sizeof(TynelReNode*));
    if (!na) tynel_data_error();
    p->allocs = na;
    p->cap_alloc = nc;
  }
  p->allocs[p->nalloc++] = n;
  return n;
}

static TynelReNode* tynel_re_parse_alt(TynelReParser* p);

static int tynel_re_parse_hex2(TynelReParser* p, uint32_t* out) {
  if (p->pos + 2 > p->len) {
    p->err = "incomplete \\x escape";
    return 0;
  }
  int hi = tynel_hex_nibble((uint16_t)p->cp[p->pos]);
  int lo = tynel_hex_nibble((uint16_t)p->cp[p->pos + 1]);
  if (hi < 0 || lo < 0) {
    p->err = "invalid \\x escape";
    return 0;
  }
  p->pos += 2;
  *out = (uint32_t)((hi << 4) | lo);
  return 1;
}

static int tynel_re_parse_class_atom(TynelReParser* p, uint32_t* out_ch, uint32_t* out_builtin) {
  *out_builtin = 0;
  uint32_t c = p->cp[p->pos++];
  if (c != '\\') {
    *out_ch = c;
    return 1;
  }
  if (p->pos >= p->len) {
    p->err = "trailing backslash in character class";
    return 0;
  }
  uint32_t e = p->cp[p->pos++];
  switch (e) {
    case 'd': case 'D': case 'w': case 'W': case 's': case 'S':
      *out_builtin = e;
      return 1;
    case 'n': *out_ch = '\n'; return 1;
    case 'r': *out_ch = '\r'; return 1;
    case 't': *out_ch = '\t'; return 1;
    case 'f': *out_ch = '\f'; return 1;
    case 'v': *out_ch = '\v'; return 1;
    case 'x': return tynel_re_parse_hex2(p, out_ch);
    default: *out_ch = e; return 1;
  }
}

static TynelReNode* tynel_re_parse_class(TynelReParser* p) {
  p->pos++; /* '[' */
  TynelReClass cls;
  memset(&cls, 0, sizeof(cls));
  cls.icase = (p->flags & TYNEL_RE_FLAG_ICASE) ? 1 : 0;
  if (p->pos < p->len && p->cp[p->pos] == '^') {
    cls.negated = 1;
    p->pos++;
  }
  int first = 1;
  while (p->pos < p->len) {
    if (!first && p->cp[p->pos] == ']') {
      p->pos++;
      int32_t idx = tynel_re_add_class(p->prog, cls);
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CLASS);
      n->class_idx = idx;
      return n;
    }
    first = 0;
    uint32_t ch1 = 0, b1 = 0;
    if (!tynel_re_parse_class_atom(p, &ch1, &b1)) {
      free(cls.ranges);
      return NULL;
    }
    if (b1 != 0) {
      tynel_re_cls_add_builtin(&cls, b1);
      continue;
    }
    if (p->pos + 1 < p->len && p->cp[p->pos] == '-' && p->cp[p->pos + 1] != ']') {
      p->pos++; /* '-' */
      uint32_t ch2 = 0, b2 = 0;
      if (!tynel_re_parse_class_atom(p, &ch2, &b2)) {
        free(cls.ranges);
        return NULL;
      }
      if (b2 != 0 || ch2 < ch1) {
        p->err = "invalid character class range";
        free(cls.ranges);
        return NULL;
      }
      tynel_re_cls_push(&cls, ch1, ch2);
    } else {
      tynel_re_cls_push(&cls, ch1, ch1);
    }
  }
  p->err = "missing closing ]";
  free(cls.ranges);
  return NULL;
}

static TynelReNode* tynel_re_parse_escape(TynelReParser* p) {
  p->pos++; /* '\\' */
  if (p->pos >= p->len) {
    p->err = "trailing backslash";
    return NULL;
  }
  uint32_t e = p->cp[p->pos++];
  switch (e) {
    case 'd': case 'D': case 'w': case 'W': case 's': case 'S': {
      TynelReClass cls;
      memset(&cls, 0, sizeof(cls));
      tynel_re_cls_add_builtin(&cls, e);
      int32_t idx = tynel_re_add_class(p->prog, cls);
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CLASS);
      n->class_idx = idx;
      return n;
    }
    case 'A': {
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_ASSERT);
      n->arg = TYNEL_RE_ASSERT_BOT;
      return n;
    }
    case 'z': {
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_ASSERT);
      n->arg = TYNEL_RE_ASSERT_EOT;
      return n;
    }
    case 'b': {
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_ASSERT);
      n->arg = TYNEL_RE_ASSERT_WORD_B;
      return n;
    }
    case 'B': {
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_ASSERT);
      n->arg = TYNEL_RE_ASSERT_NON_WORD_B;
      return n;
    }
    case 'n': { TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR); n->ch = '\n'; n->flags = p->flags; return n; }
    case 'r': { TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR); n->ch = '\r'; n->flags = p->flags; return n; }
    case 't': { TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR); n->ch = '\t'; n->flags = p->flags; return n; }
    case 'f': { TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR); n->ch = '\f'; n->flags = p->flags; return n; }
    case 'v': { TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR); n->ch = '\v'; n->flags = p->flags; return n; }
    case 'x': {
      uint32_t ch = 0;
      if (!tynel_re_parse_hex2(p, &ch)) return NULL;
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR);
      n->ch = ch;
      n->flags = p->flags;
      return n;
    }
    default: {
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR);
      n->ch = e;
      n->flags = p->flags;
      return n;
    }
  }
}

static TynelReNode* tynel_re_parse_atom(TynelReParser* p) {
  if (p->depth >= TYNEL_RE_MAX_DEPTH) {
    p->err = "regex nesting depth exceeded";
    return NULL;
  }
  uint32_t c = p->cp[p->pos];
  switch (c) {
    case '(': {
      p->pos++;
      if (p->pos < p->len && p->cp[p->pos] == '?') {
        p->pos++;
        if (p->pos < p->len && p->cp[p->pos] == ':') {
          p->pos++;
          p->depth++;
          TynelReNode* inner = tynel_re_parse_alt(p);
          p->depth--;
          if (!inner) return NULL;
          if (p->pos >= p->len || p->cp[p->pos] != ')') {
            p->err = "missing closing )";
            return NULL;
          }
          p->pos++;
          return inner;
        }
        /* inline flags (?ims) or (?ims:...) */
        uint8_t new_flags = p->flags;
        int neg = 0;
        int any = 0;
        while (p->pos < p->len) {
          uint32_t fc = p->cp[p->pos];
          if (fc == '-') {
            if (neg) { p->err = "invalid inline flag"; return NULL; }
            neg = 1;
            p->pos++;
          } else if (fc == 'i' || fc == 'm' || fc == 's') {
            uint8_t bit = (fc == 'i') ? TYNEL_RE_FLAG_ICASE : (fc == 'm' ? TYNEL_RE_FLAG_MULTILINE : TYNEL_RE_FLAG_DOTALL);
            if (neg) new_flags = (uint8_t)(new_flags & ~bit);
            else new_flags = (uint8_t)(new_flags | bit);
            any = 1;
            p->pos++;
          } else if (fc == ')') {
            if (!any) { p->err = "empty flag group"; return NULL; }
            p->pos++;
            p->flags = new_flags;
            return tynel_re_node_new(p, TYNEL_RE_AST_EMPTY);
          } else if (fc == ':') {
            p->pos++;
            uint8_t saved = p->flags;
            p->flags = new_flags;
            p->depth++;
            TynelReNode* inner = tynel_re_parse_alt(p);
            p->depth--;
            p->flags = saved;
            if (!inner) return NULL;
            if (p->pos >= p->len || p->cp[p->pos] != ')') {
              p->err = "missing closing )";
              return NULL;
            }
            p->pos++;
            return inner;
          } else {
            p->err = "unsupported inline group syntax";
            return NULL;
          }
        }
        p->err = "unterminated (?...) group";
        return NULL;
      }
      int32_t grp = p->ngroups++;
      if (grp >= TYNEL_RE_MAX_CAPS) {
        p->err = "too many capture groups";
        return NULL;
      }
      p->depth++;
      TynelReNode* inner = tynel_re_parse_alt(p);
      p->depth--;
      if (!inner) return NULL;
      if (p->pos >= p->len || p->cp[p->pos] != ')') {
        p->err = "missing closing )";
        return NULL;
      }
      p->pos++;
      TynelReNode* cap = tynel_re_node_new(p, TYNEL_RE_AST_CAPTURE);
      cap->arg = grp;
      cap->left = inner;
      return cap;
    }
    case '[':
      return tynel_re_parse_class(p);
    case '\\':
      return tynel_re_parse_escape(p);
    case '.': {
      p->pos++;
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_ANY);
      n->flags = p->flags;
      return n;
    }
    case '^': {
      p->pos++;
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_ASSERT);
      n->arg = (p->flags & TYNEL_RE_FLAG_MULTILINE) ? TYNEL_RE_ASSERT_BOL : TYNEL_RE_ASSERT_BOT;
      return n;
    }
    case '$': {
      p->pos++;
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_ASSERT);
      n->arg = (p->flags & TYNEL_RE_FLAG_MULTILINE) ? TYNEL_RE_ASSERT_EOL : TYNEL_RE_ASSERT_EOT;
      return n;
    }
    case '*': case '+': case '?':
      p->err = "missing argument to repetition operator";
      return NULL;
    default: {
      p->pos++;
      TynelReNode* n = tynel_re_node_new(p, TYNEL_RE_AST_CHAR);
      n->ch = c;
      n->flags = p->flags;
      return n;
    }
  }
}

static TynelReNode* tynel_re_parse_quantified(TynelReParser* p) {
  TynelReNode* atom = tynel_re_parse_atom(p);
  if (!atom) return NULL;
  while (p->pos < p->len) {
    uint32_t c = p->cp[p->pos];
    int32_t mn = 0, mx = -1;
    if (c == '*') {
      mn = 0; mx = -1; p->pos++;
    } else if (c == '+') {
      mn = 1; mx = -1; p->pos++;
    } else if (c == '?') {
      mn = 0; mx = 1; p->pos++;
    } else if (c == '{') {
      int32_t save = p->pos;
      p->pos++;
      int32_t v1 = 0, d1 = 0;
      while (p->pos < p->len && p->cp[p->pos] >= '0' && p->cp[p->pos] <= '9') {
        if (v1 > 1000) { p->err = "repetition count too large"; return NULL; }
        v1 = v1 * 10 + (int32_t)(p->cp[p->pos++] - '0');
        d1++;
      }
      if (d1 == 0) {
        p->pos = save;
        break;
      }
      mn = v1;
      mx = v1;
      if (p->pos < p->len && p->cp[p->pos] == ',') {
        p->pos++;
        int32_t v2 = 0, d2 = 0;
        while (p->pos < p->len && p->cp[p->pos] >= '0' && p->cp[p->pos] <= '9') {
          if (v2 > 1000) { p->err = "repetition count too large"; return NULL; }
          v2 = v2 * 10 + (int32_t)(p->cp[p->pos++] - '0');
          d2++;
        }
        mx = d2 > 0 ? v2 : -1;
      }
      if (p->pos >= p->len || p->cp[p->pos] != '}') {
        p->pos = save;
        break;
      }
      p->pos++;
      if (mx >= 0 && mx < mn) {
        p->err = "invalid repeat size";
        return NULL;
      }
    } else {
      break;
    }
    if (atom->kind == TYNEL_RE_AST_EMPTY || atom->kind == TYNEL_RE_AST_ASSERT) {
      p->err = "invalid repeat target";
      return NULL;
    }
    uint8_t lazy = 0;
    if (p->pos < p->len && p->cp[p->pos] == '?') {
      lazy = 1;
      p->pos++;
    }
    TynelReNode* rep = tynel_re_node_new(p, TYNEL_RE_AST_REPEAT);
    rep->left = atom;
    rep->min_rep = mn;
    rep->max_rep = mx;
    rep->lazy = lazy;
    atom = rep;
  }
  return atom;
}

static TynelReNode* tynel_re_parse_concat(TynelReParser* p) {
  TynelReNode* acc = NULL;
  while (p->pos < p->len && p->cp[p->pos] != '|' && p->cp[p->pos] != ')') {
    TynelReNode* item = tynel_re_parse_quantified(p);
    if (!item) return NULL;
    if (!acc) {
      acc = item;
    } else {
      TynelReNode* cat = tynel_re_node_new(p, TYNEL_RE_AST_CONCAT);
      cat->left = acc;
      cat->right = item;
      acc = cat;
    }
  }
  return acc ? acc : tynel_re_node_new(p, TYNEL_RE_AST_EMPTY);
}

static TynelReNode* tynel_re_parse_alt(TynelReParser* p) {
  TynelReNode* left = tynel_re_parse_concat(p);
  if (!left) return NULL;
  while (p->pos < p->len && p->cp[p->pos] == '|') {
    p->pos++;
    TynelReNode* right = tynel_re_parse_concat(p);
    if (!right) return NULL;
    TynelReNode* alt = tynel_re_node_new(p, TYNEL_RE_AST_ALT);
    alt->left = left;
    alt->right = right;
    left = alt;
  }
  return left;
}

static void tynel_re_compile_node(TynelReProg* prog, const TynelReNode* n) {
  if (!n) return;
  switch (n->kind) {
    case TYNEL_RE_AST_EMPTY:
      return;
    case TYNEL_RE_AST_CHAR: {
      TynelReInst inst;
      memset(&inst, 0, sizeof(inst));
      inst.op = TYNEL_RE_OP_CHAR;
      inst.ch = n->ch;
      inst.flags = n->flags;
      int32_t idx = tynel_re_emit(prog, inst);
      prog->insts[idx].out1 = idx + 1;
      return;
    }
    case TYNEL_RE_AST_ANY: {
      TynelReInst inst;
      memset(&inst, 0, sizeof(inst));
      inst.op = TYNEL_RE_OP_ANY;
      inst.flags = n->flags;
      int32_t idx = tynel_re_emit(prog, inst);
      prog->insts[idx].out1 = idx + 1;
      return;
    }
    case TYNEL_RE_AST_CLASS: {
      TynelReInst inst;
      memset(&inst, 0, sizeof(inst));
      inst.op = TYNEL_RE_OP_CLASS;
      inst.class_idx = n->class_idx;
      int32_t idx = tynel_re_emit(prog, inst);
      prog->insts[idx].out1 = idx + 1;
      return;
    }
    case TYNEL_RE_AST_ASSERT: {
      TynelReInst inst;
      memset(&inst, 0, sizeof(inst));
      inst.op = TYNEL_RE_OP_ASSERT;
      inst.arg = n->arg;
      int32_t idx = tynel_re_emit(prog, inst);
      prog->insts[idx].out1 = idx + 1;
      return;
    }
    case TYNEL_RE_AST_CONCAT:
      tynel_re_compile_node(prog, n->left);
      tynel_re_compile_node(prog, n->right);
      return;
    case TYNEL_RE_AST_ALT: {
      TynelReInst sp;
      memset(&sp, 0, sizeof(sp));
      sp.op = TYNEL_RE_OP_SPLIT;
      int32_t sp_idx = tynel_re_emit(prog, sp);
      int32_t l_start = prog->ninst;
      tynel_re_compile_node(prog, n->left);
      TynelReInst jp;
      memset(&jp, 0, sizeof(jp));
      jp.op = TYNEL_RE_OP_JMP;
      int32_t jp_idx = tynel_re_emit(prog, jp);
      int32_t r_start = prog->ninst;
      tynel_re_compile_node(prog, n->right);
      int32_t end_idx = prog->ninst;
      prog->insts[sp_idx].out1 = l_start;
      prog->insts[sp_idx].out2 = r_start;
      prog->insts[jp_idx].out1 = end_idx;
      return;
    }
    case TYNEL_RE_AST_CAPTURE: {
      TynelReInst s1, s2;
      memset(&s1, 0, sizeof(s1));
      s1.op = TYNEL_RE_OP_SAVE;
      s1.arg = n->arg * 2;
      int32_t i1 = tynel_re_emit(prog, s1);
      prog->insts[i1].out1 = i1 + 1;
      tynel_re_compile_node(prog, n->left);
      memset(&s2, 0, sizeof(s2));
      s2.op = TYNEL_RE_OP_SAVE;
      s2.arg = n->arg * 2 + 1;
      int32_t i2 = tynel_re_emit(prog, s2);
      prog->insts[i2].out1 = i2 + 1;
      return;
    }
    case TYNEL_RE_AST_REPEAT: {
      for (int32_t i = 0; i < n->min_rep; i++) {
        tynel_re_compile_node(prog, n->left);
      }
      if (n->max_rep < 0) {
        /* unbounded tail: (left)* */
        TynelReInst sp;
        memset(&sp, 0, sizeof(sp));
        sp.op = TYNEL_RE_OP_SPLIT;
        int32_t sp_idx = tynel_re_emit(prog, sp);
        int32_t body_start = prog->ninst;
        tynel_re_compile_node(prog, n->left);
        TynelReInst jp;
        memset(&jp, 0, sizeof(jp));
        jp.op = TYNEL_RE_OP_JMP;
        jp.out1 = sp_idx;
        tynel_re_emit(prog, jp);
        int32_t end_idx = prog->ninst;
        if (n->lazy) {
          prog->insts[sp_idx].out1 = end_idx;
          prog->insts[sp_idx].out2 = body_start;
        } else {
          prog->insts[sp_idx].out1 = body_start;
          prog->insts[sp_idx].out2 = end_idx;
        }
      } else {
        int32_t opt_cnt = n->max_rep - n->min_rep;
        for (int32_t i = 0; i < opt_cnt; i++) {
          TynelReInst sp;
          memset(&sp, 0, sizeof(sp));
          sp.op = TYNEL_RE_OP_SPLIT;
          int32_t sp_idx = tynel_re_emit(prog, sp);
          int32_t body_start = prog->ninst;
          tynel_re_compile_node(prog, n->left);
          int32_t end_idx = prog->ninst;
          if (n->lazy) {
            prog->insts[sp_idx].out1 = end_idx;
            prog->insts[sp_idx].out2 = body_start;
          } else {
            prog->insts[sp_idx].out1 = body_start;
            prog->insts[sp_idx].out2 = end_idx;
          }
        }
      }
      return;
    }
  }
}

static TynelReProg* tynel_re_compile_prog(TynelString pattern, TynelString* out_err) {
  uint32_t* cp = NULL;
  int32_t* off = NULL;
  int32_t ncp = 0;
  tynel_re_unpack_u16(pattern, &cp, &off, &ncp);

  TynelReProg* prog = (TynelReProg*)calloc(1, sizeof(TynelReProg));
  if (!prog) tynel_data_error();

  TynelReParser p;
  memset(&p, 0, sizeof(p));
  p.cp = cp;
  p.len = ncp;
  p.ngroups = 1;
  p.prog = prog;

  TynelReNode* root = tynel_re_parse_alt(&p);
  if (root && p.pos < p.len) {
    p.err = "unexpected closing )";
    root = NULL;
  }
  if (!root || p.err) {
    if (out_err) {
      *out_err = tynel_concat(
          tynel_ascii_to_string("invalid regex pattern: "),
          tynel_ascii_to_string(p.err ? p.err : "syntax error"));
    }
    for (int32_t i = 0; i < p.nalloc; i++) free(p.allocs[i]);
    free(p.allocs);
    tynel_re_prog_free(prog);
    free(cp);
    free(off);
    return NULL;
  }

  /* Emit unanchored prefix: (?:.*?)(group0) so PikeVM finds leftmost-first in O(n*m) */
  /* Wrap root in SAVE 0 .. SAVE 1 */
  TynelReInst s0, s1, m;
  memset(&s0, 0, sizeof(s0));
  s0.op = TYNEL_RE_OP_SAVE;
  s0.arg = 0;
  int32_t i0 = tynel_re_emit(prog, s0);
  prog->insts[i0].out1 = i0 + 1;

  tynel_re_compile_node(prog, root);

  memset(&s1, 0, sizeof(s1));
  s1.op = TYNEL_RE_OP_SAVE;
  s1.arg = 1;
  int32_t i1 = tynel_re_emit(prog, s1);
  prog->insts[i1].out1 = i1 + 1;

  memset(&m, 0, sizeof(m));
  m.op = TYNEL_RE_OP_MATCH;
  tynel_re_emit(prog, m);

  prog->ngroups = p.ngroups;
  for (int32_t i = 0; i < p.nalloc; i++) free(p.allocs[i]);
  free(p.allocs);
  free(cp);
  free(off);
  return prog;
}

/* PikeVM thread & thread-list */
typedef struct TynelReThread {
  int32_t pc;
  int32_t slots[TYNEL_RE_MAX_SLOTS];
} TynelReThread;

typedef struct TynelReList {
  TynelReThread* threads;
  int32_t count;
  int32_t* gen;
  int32_t cur_gen;
} TynelReList;

static int tynel_re_check_assert(int32_t kind, const uint32_t* cp, int32_t len, int32_t pos) {
  switch (kind) {
    case TYNEL_RE_ASSERT_BOT: return pos == 0;
    case TYNEL_RE_ASSERT_EOT: return pos == len;
    case TYNEL_RE_ASSERT_BOL: return pos == 0 || cp[pos - 1] == '\n';
    case TYNEL_RE_ASSERT_EOL: return pos == len || cp[pos] == '\n';
    case TYNEL_RE_ASSERT_WORD_B: {
      int prev_w = (pos > 0) && tynel_re_is_word(cp[pos - 1]);
      int next_w = (pos < len) && tynel_re_is_word(cp[pos]);
      return prev_w != next_w;
    }
    case TYNEL_RE_ASSERT_NON_WORD_B: {
      int prev_w = (pos > 0) && tynel_re_is_word(cp[pos - 1]);
      int next_w = (pos < len) && tynel_re_is_word(cp[pos]);
      return prev_w == next_w;
    }
    default: return 0;
  }
}

static void tynel_re_add_thread(
    const TynelReProg* prog,
    TynelReList* list,
    int32_t pc,
    const int32_t* slots,
    int32_t nslots,
    const uint32_t* cp,
    int32_t len,
    int32_t pos) {
  if (list->gen[pc] == list->cur_gen) return;
  list->gen[pc] = list->cur_gen;

  const TynelReInst* inst = &prog->insts[pc];
  switch (inst->op) {
    case TYNEL_RE_OP_JMP:
      tynel_re_add_thread(prog, list, inst->out1, slots, nslots, cp, len, pos);
      return;
    case TYNEL_RE_OP_SPLIT:
      tynel_re_add_thread(prog, list, inst->out1, slots, nslots, cp, len, pos);
      tynel_re_add_thread(prog, list, inst->out2, slots, nslots, cp, len, pos);
      return;
    case TYNEL_RE_OP_SAVE: {
      int32_t tmp[TYNEL_RE_MAX_SLOTS];
      memcpy(tmp, slots, (size_t)nslots * sizeof(int32_t));
      if (inst->arg >= 0 && inst->arg < nslots) {
        tmp[inst->arg] = pos;
      }
      tynel_re_add_thread(prog, list, inst->out1, tmp, nslots, cp, len, pos);
      return;
    }
    case TYNEL_RE_OP_ASSERT:
      if (tynel_re_check_assert(inst->arg, cp, len, pos)) {
        tynel_re_add_thread(prog, list, inst->out1, slots, nslots, cp, len, pos);
      }
      return;
    default: {
      TynelReThread* t = &list->threads[list->count++];
      t->pc = pc;
      memcpy(t->slots, slots, (size_t)nslots * sizeof(int32_t));
      return;
    }
  }
}

/* Unanchored leftmost-first PikeVM search starting at codepoint index start_pos. */
static int tynel_re_exec_from(
    const TynelReProg* prog,
    const uint32_t* cp,
    int32_t len,
    int32_t start_pos,
    int32_t* out_slots) {
  int32_t nslots = prog->ngroups * 2;
  if (nslots > TYNEL_RE_MAX_SLOTS) nslots = TYNEL_RE_MAX_SLOTS;

  TynelReList cur, nxt;
  cur.threads = (TynelReThread*)malloc((size_t)prog->ninst * sizeof(TynelReThread));
  nxt.threads = (TynelReThread*)malloc((size_t)prog->ninst * sizeof(TynelReThread));
  cur.gen = (int32_t*)calloc((size_t)prog->ninst, sizeof(int32_t));
  nxt.gen = (int32_t*)calloc((size_t)prog->ninst, sizeof(int32_t));
  if (!cur.threads || !nxt.threads || !cur.gen || !nxt.gen) tynel_data_error();
  cur.count = 0;
  cur.cur_gen = 1;
  nxt.count = 0;
  nxt.cur_gen = 1;

  int32_t init_slots[TYNEL_RE_MAX_SLOTS];
  for (int32_t i = 0; i < nslots; i++) init_slots[i] = -1;

  int matched = 0;
  int32_t best_slots[TYNEL_RE_MAX_SLOTS];
  for (int32_t i = 0; i < nslots; i++) best_slots[i] = -1;

  for (int32_t pos = start_pos; pos <= len; pos++) {
    /* If no match found yet, spawn a new unanchored search thread at pos */
    if (!matched) {
      if (cur.count == 0) cur.cur_gen++;
      tynel_re_add_thread(prog, &cur, 0, init_slots, nslots, cp, len, pos);
    }
    if (cur.count == 0) {
      if (matched) break;
      continue;
    }

    nxt.count = 0;
    nxt.cur_gen++;
    uint32_t ch = (pos < len) ? cp[pos] : 0u;

    for (int32_t i = 0; i < cur.count; i++) {
      TynelReThread* t = &cur.threads[i];
      const TynelReInst* inst = &prog->insts[t->pc];
      if (inst->op == TYNEL_RE_OP_MATCH) {
        matched = 1;
        memcpy(best_slots, t->slots, (size_t)nslots * sizeof(int32_t));
        /* Leftmost-first: lower-priority threads at this pos are discarded */
        break;
      }
      if (pos >= len) continue;
      int ok = 0;
      switch (inst->op) {
        case TYNEL_RE_OP_CHAR:
          if (inst->flags & TYNEL_RE_FLAG_ICASE) {
            ok = (tynel_re_fold_ascii(ch) == tynel_re_fold_ascii(inst->ch));
          } else {
            ok = (ch == inst->ch);
          }
          break;
        case TYNEL_RE_OP_ANY:
          ok = (inst->flags & TYNEL_RE_FLAG_DOTALL) ? 1 : (ch != '\n');
          break;
        case TYNEL_RE_OP_CLASS:
          ok = tynel_re_class_match(&prog->classes[inst->class_idx], ch);
          break;
        default:
          break;
      }
      if (ok) {
        tynel_re_add_thread(prog, &nxt, inst->out1, t->slots, nslots, cp, len, pos + 1);
      }
    }

    TynelReList tmp = cur;
    cur = nxt;
    nxt = tmp;
    if (matched && cur.count == 0) break;
  }

  free(cur.threads);
  free(nxt.threads);
  free(cur.gen);
  free(nxt.gen);
  if (matched) {
    memcpy(out_slots, best_slots, (size_t)nslots * sizeof(int32_t));
  }
  return matched;
}

/* Expand replacement string ($1, ${1}, $$) into StringBuilder */
static void tynel_re_expand_into(
    TynelStringBuilder* sb,
    TynelString rep,
    TynelString input,
    const int32_t* u16_off,
    const int32_t* slots,
    int32_t ngroups) {
  for (int32_t i = 0; i < rep.length; ) {
    uint16_t c = rep.data[i];
    if (c != '$' || i + 1 >= rep.length) {
      tynel_text_sb_append_char(sb, (double)c);
      i++;
      continue;
    }
    uint16_t nx = rep.data[i + 1];
    if (nx == '$') {
      tynel_text_sb_append_char(sb, (double)'$');
      i += 2;
      continue;
    }
    int32_t grp = -1;
    int32_t next_i = i;
    if (nx == '{') {
      int32_t j = i + 2;
      int32_t num = 0;
      int digits = 0;
      while (j < rep.length && rep.data[j] >= '0' && rep.data[j] <= '9') {
        num = num * 10 + (int32_t)(rep.data[j] - '0');
        digits++;
        j++;
      }
      if (digits > 0 && j < rep.length && rep.data[j] == '}') {
        grp = num;
        next_i = j + 1;
      }
    } else if (nx >= '0' && nx <= '9') {
      int32_t j = i + 1;
      int32_t num = 0;
      while (j < rep.length && rep.data[j] >= '0' && rep.data[j] <= '9') {
        num = num * 10 + (int32_t)(rep.data[j] - '0');
        j++;
      }
      grp = num;
      next_i = j;
    }
    if (grp >= 0) {
      if (grp < ngroups) {
        int32_t cs = slots[grp * 2];
        int32_t ce = slots[grp * 2 + 1];
        if (cs >= 0 && ce >= cs) {
          tynel_text_sb_append(sb, tynel_copy_u16_slice(input.data, u16_off[cs], u16_off[ce]));
        }
      }
      i = next_i;
    } else {
      tynel_text_sb_append_char(sb, (double)'$');
      i++;
    }
  }
}

/* ------------------------------------------------------------------ */
/* Public C99 Native ABI v1 helpers for @tynel/regex (10 bindings)    */
/* ------------------------------------------------------------------ */

static uint8_t tynel_regex_compile_raw(TynelString pattern, TynelString* out_pat, TynelString* out_err) {
  *out_pat = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  TynelReProg* prog = tynel_re_compile_prog(pattern, out_err);
  if (!prog) return 0;
  tynel_re_prog_free(prog);
  *out_pat = pattern;
  return 1;
}

static uint8_t tynel_regex_compile_with_flags_raw(
    TynelString pattern,
    TynelString flags,
    TynelString* out_pat,
    TynelString* out_err) {
  *out_pat = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  int seen_i = 0, seen_m = 0, seen_s = 0;
  char fbuf[8];
  int flen = 0;
  for (int32_t i = 0; i < flags.length; i++) {
    uint16_t c = flags.data[i];
    if (c == 'i') {
      if (seen_i) { *out_err = tynel_ascii_to_string("duplicate regex flag: i"); return 0; }
      seen_i = 1; fbuf[flen++] = 'i';
    } else if (c == 'm') {
      if (seen_m) { *out_err = tynel_ascii_to_string("duplicate regex flag: m"); return 0; }
      seen_m = 1; fbuf[flen++] = 'm';
    } else if (c == 's') {
      if (seen_s) { *out_err = tynel_ascii_to_string("duplicate regex flag: s"); return 0; }
      seen_s = 1; fbuf[flen++] = 's';
    } else {
      *out_err = tynel_ascii_to_string("unsupported regex flag");
      return 0;
    }
  }
  fbuf[flen] = '\0';
  TynelString canonical = pattern;
  if (flen > 0) {
    char pref[12];
    snprintf(pref, sizeof(pref), "(?%s)", fbuf);
    canonical = tynel_concat(tynel_ascii_to_string(pref), pattern);
  }
  return tynel_regex_compile_raw(canonical, out_pat, out_err);
}

static TynelString tynel_regex_escape(TynelString literal) {
  TynelStringBuilder* sb = tynel_text_sb_with_capacity((double)(literal.length + 8));
  for (int32_t i = 0; i < literal.length; i++) {
    uint16_t c = literal.data[i];
    if (c == '\\' || c == '.' || c == '+' || c == '*' || c == '?' ||
        c == '(' || c == ')' || c == '|' || c == '[' || c == ']' ||
        c == '{' || c == '}' || c == '^' || c == '$') {
      tynel_text_sb_append_char(sb, (double)'\\');
    }
    tynel_text_sb_append_char(sb, (double)c);
  }
  return tynel_text_sb_to_string(sb);
}

static uint8_t tynel_regex_test_pat(TynelString pattern, TynelString input) {
  TynelReProg* prog = tynel_re_compile_prog(pattern, NULL);
  if (!prog) return 0;
  uint32_t* cp = NULL;
  int32_t* off = NULL;
  int32_t ncp = 0;
  tynel_re_unpack_u16(input, &cp, &off, &ncp);
  int32_t slots[TYNEL_RE_MAX_SLOTS];
  int ok = tynel_re_exec_from(prog, cp, ncp, 0, slots);
  free(cp);
  free(off);
  tynel_re_prog_free(prog);
  return ok ? 1 : 0;
}

static uint8_t tynel_regex_find_pat(
    TynelString pattern,
    TynelString input,
    TynelString* out_text,
    double* out_start,
    double* out_end,
    TynelSlice* out_groups) {
  *out_text = (TynelString){ NULL, 0 };
  *out_start = -1.0;
  *out_end = -1.0;
  *out_groups = (TynelSlice){ NULL, 0, 0 };
  TynelReProg* prog = tynel_re_compile_prog(pattern, NULL);
  if (!prog) return 0;
  uint32_t* cp = NULL;
  int32_t* off = NULL;
  int32_t ncp = 0;
  tynel_re_unpack_u16(input, &cp, &off, &ncp);
  int32_t slots[TYNEL_RE_MAX_SLOTS];
  int ok = tynel_re_exec_from(prog, cp, ncp, 0, slots);
  if (ok) {
    int32_t s_u16 = off[slots[0]];
    int32_t e_u16 = off[slots[1]];
    *out_text = tynel_copy_u16_slice(input.data, s_u16, e_u16);
    *out_start = (double)s_u16;
    *out_end = (double)e_u16;
    int32_t ng = prog->ngroups;
    TynelString* garr = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)ng * sizeof(TynelString));
    for (int32_t g = 0; g < ng; g++) {
      int32_t gs = slots[g * 2];
      int32_t ge = slots[g * 2 + 1];
      if (gs >= 0 && ge >= gs) {
        garr[g] = tynel_copy_u16_slice(input.data, off[gs], off[ge]);
      } else {
        garr[g] = (TynelString){ NULL, 0 };
      }
    }
    out_groups->data = garr;
    out_groups->length = ng;
    out_groups->capacity = ng;
  }
  free(cp);
  free(off);
  tynel_re_prog_free(prog);
  return ok ? 1 : 0;
}

typedef struct TynelReMatchRaw {
  TynelString text;
  double start;
  double end;
  TynelSlice groups;
} TynelReMatchRaw;

static int32_t tynel_regex_find_all_pat(
    TynelString pattern,
    TynelString input,
    double limit_d,
    TynelReMatchRaw** out_matches) {
  *out_matches = NULL;
  int32_t max_n = -1;
  if (!isnan(limit_d) && !(isinf(limit_d) && limit_d > 0.0)) {
    if (limit_d == 0.0) return 0;
    if (limit_d > 0.0) {
      max_n = (int32_t)trunc(limit_d);
      if (max_n == 0) return 0;
    }
  }
  TynelReProg* prog = tynel_re_compile_prog(pattern, NULL);
  if (!prog) return 0;
  uint32_t* cp = NULL;
  int32_t* off = NULL;
  int32_t ncp = 0;
  tynel_re_unpack_u16(input, &cp, &off, &ncp);

  int32_t cap = 8, count = 0;
  TynelReMatchRaw* arr = (TynelReMatchRaw*)malloc((size_t)cap * sizeof(TynelReMatchRaw));
  if (!arr) tynel_data_error();
  int32_t pos = 0;
  int32_t slots[TYNEL_RE_MAX_SLOTS];

  while (pos <= ncp && (max_n < 0 || count < max_n)) {
    if (!tynel_re_exec_from(prog, cp, ncp, pos, slots)) break;
    int32_t s_u16 = off[slots[0]];
    int32_t e_u16 = off[slots[1]];
    if (count >= cap) {
      cap *= 2;
      arr = (TynelReMatchRaw*)realloc(arr, (size_t)cap * sizeof(TynelReMatchRaw));
      if (!arr) tynel_data_error();
    }
    arr[count].text = tynel_copy_u16_slice(input.data, s_u16, e_u16);
    arr[count].start = (double)s_u16;
    arr[count].end = (double)e_u16;
    int32_t ng = prog->ngroups;
    TynelString* garr = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)ng * sizeof(TynelString));
    for (int32_t g = 0; g < ng; g++) {
      int32_t gs = slots[g * 2];
      int32_t ge = slots[g * 2 + 1];
      if (gs >= 0 && ge >= gs) {
        garr[g] = tynel_copy_u16_slice(input.data, off[gs], off[ge]);
      } else {
        garr[g] = (TynelString){ NULL, 0 };
      }
    }
    arr[count].groups = (TynelSlice){ garr, ng, ng };
    count++;

    if (slots[1] > pos) {
      pos = slots[1];
    } else {
      pos = slots[1] + 1;
    }
  }

  free(cp);
  free(off);
  tynel_re_prog_free(prog);
  if (count == 0) {
    free(arr);
    return 0;
  }
  *out_matches = arr;
  return count;
}

static TynelString tynel_regex_replace_pat(TynelString pattern, TynelString input, TynelString rep, int replace_all) {
  TynelReProg* prog = tynel_re_compile_prog(pattern, NULL);
  if (!prog) return input;
  uint32_t* cp = NULL;
  int32_t* off = NULL;
  int32_t ncp = 0;
  tynel_re_unpack_u16(input, &cp, &off, &ncp);

  TynelStringBuilder* sb = tynel_text_sb_with_capacity((double)(input.length + 16));
  int32_t pos = 0;
  int32_t last_emit = 0;
  int32_t slots[TYNEL_RE_MAX_SLOTS];

  while (pos <= ncp) {
    if (!tynel_re_exec_from(prog, cp, ncp, pos, slots)) break;
    if (slots[0] > last_emit) {
      tynel_text_sb_append(sb, tynel_copy_u16_slice(input.data, off[last_emit], off[slots[0]]));
    }
    tynel_re_expand_into(sb, rep, input, off, slots, prog->ngroups);
    last_emit = slots[1];
    if (!replace_all) break;
    if (slots[1] > pos) {
      pos = slots[1];
    } else {
      if (pos < ncp) {
        tynel_text_sb_append(sb, tynel_copy_u16_slice(input.data, off[pos], off[pos + 1]));
        last_emit = pos + 1;
      }
      pos = pos + 1;
    }
  }
  if (last_emit < ncp) {
    tynel_text_sb_append(sb, tynel_copy_u16_slice(input.data, off[last_emit], off[ncp]));
  }
  free(cp);
  free(off);
  tynel_re_prog_free(prog);
  return tynel_text_sb_to_string(sb);
}

static TynelSlice tynel_regex_split_pat(TynelString pattern, TynelString input, double limit_d) {
  int32_t max_parts = -1;
  if (!isnan(limit_d) && !(isinf(limit_d) && limit_d > 0.0) && limit_d > 0.0) {
    max_parts = (int32_t)trunc(limit_d);
    if (max_parts < 1) max_parts = -1;
  }
  TynelReProg* prog = tynel_re_compile_prog(pattern, NULL);
  if (!prog) {
    TynelString* one = (TynelString*)tynel_arena_alloc(&tynel_global_arena, sizeof(TynelString));
    one[0] = input;
    return (TynelSlice){ one, 1, 1 };
  }
  uint32_t* cp = NULL;
  int32_t* off = NULL;
  int32_t ncp = 0;
  tynel_re_unpack_u16(input, &cp, &off, &ncp);

  int32_t cap = 8, count = 0;
  TynelString* parts = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  if (!parts) tynel_data_error();
  int32_t pos = 0;
  int32_t last_emit = 0;
  int32_t slots[TYNEL_RE_MAX_SLOTS];

  while (pos <= ncp) {
    if (max_parts > 0 && count + 1 >= max_parts) break;
    if (!tynel_re_exec_from(prog, cp, ncp, pos, slots)) break;
    if (count >= cap) {
      cap *= 2;
      parts = (TynelString*)realloc(parts, (size_t)cap * sizeof(TynelString));
      if (!parts) tynel_data_error();
    }
    parts[count++] = tynel_copy_u16_slice(input.data, off[last_emit], off[slots[0]]);
    last_emit = slots[1];
    if (slots[1] > pos) {
      pos = slots[1];
    } else {
      pos = slots[1] + 1;
    }
  }
  if (count >= cap) {
    cap += 1;
    parts = (TynelString*)realloc(parts, (size_t)cap * sizeof(TynelString));
    if (!parts) tynel_data_error();
  }
  parts[count++] = tynel_copy_u16_slice(input.data, off[last_emit], off[ncp]);

  TynelString* out_arr = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)count * sizeof(TynelString));
  memcpy(out_arr, parts, (size_t)count * sizeof(TynelString));
  free(parts);
  free(cp);
  free(off);
  tynel_re_prog_free(prog);
  return (TynelSlice){ out_arr, count, count };
}

#endif /* TYNEL_C99_REGEX_H */
