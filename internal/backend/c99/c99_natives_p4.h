/* Tynel C99 Native ABI v1 Phase 4a runtime helpers:
 * - @tynel/text (remaining 12: pad_start, pad_end, replace, replace_all, to_lower_case, to_upper_case, split, split_n, parse_int_radix, parse_number, utf16_offset_to_utf8, utf8_offset_to_utf16)
 * - @tynel/bytes (remaining 2: bytes_from_hex, bytes_to_utf8)
 * - @tynel/path (remaining 3: relative, parse, format)
 * - @tynel/encoding (all 14)
 * - @tynel/time (all 9)
 */

#include <errno.h>
#include <time.h>
#ifdef _WIN32
#include <windows.h>
#else
#include <unistd.h>
#endif

/* =========================================================================
 * UTF-8 <-> TynelString helpers
 * ========================================================================= */

static uint8_t* tynel_string_to_utf8_cstr(TynelString s, size_t* out_len) {
  size_t blen = (size_t)tynel_text_utf8_byte_len(s);
  uint8_t* buf = (uint8_t*)tynel_arena_alloc(&tynel_global_arena, blen + 1u);
  size_t pos = 0;
  for (int32_t i = 0; i < s.length; i++) {
    uint32_t cp = s.data[i];
    if (cp >= 0xD800u && cp <= 0xDBFFu && i + 1 < s.length) {
      uint32_t lo = s.data[i + 1];
      if (lo >= 0xDC00u && lo <= 0xDFFFu) {
        cp = 0x10000u + (((cp - 0xD800u) << 10) | (lo - 0xDC00u));
        i++;
      }
    }
    if (cp < 0x80u) {
      buf[pos++] = (uint8_t)cp;
    } else if (cp < 0x800u) {
      buf[pos++] = (uint8_t)(0xC0u | (cp >> 6));
      buf[pos++] = (uint8_t)(0x80u | (cp & 0x3Fu));
    } else if (cp < 0x10000u) {
      buf[pos++] = (uint8_t)(0xE0u | (cp >> 12));
      buf[pos++] = (uint8_t)(0x80u | ((cp >> 6) & 0x3Fu));
      buf[pos++] = (uint8_t)(0x80u | (cp & 0x3Fu));
    } else {
      buf[pos++] = (uint8_t)(0xF0u | (cp >> 18));
      buf[pos++] = (uint8_t)(0x80u | ((cp >> 12) & 0x3Fu));
      buf[pos++] = (uint8_t)(0x80u | ((cp >> 6) & 0x3Fu));
      buf[pos++] = (uint8_t)(0x80u | (cp & 0x3Fu));
    }
  }
  buf[pos] = '\0';
  if (out_len) *out_len = pos;
  return buf;
}

static int tynel_utf8_valid_and_decode(const uint8_t* src, size_t len, TynelString* out_str) {
  uint16_t* buf = len > 0 ? (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (len + 1u) * sizeof(uint16_t)) : NULL;
  int32_t ulen = 0;
  size_t i = 0;
  while (i < len) {
    uint8_t b0 = src[i];
    uint32_t cp = 0;
    if (b0 < 0x80u) {
      cp = b0;
      i += 1u;
    } else if (b0 >= 0xC2u && b0 <= 0xDFu) {
      if (i + 1u >= len) return 0;
      uint8_t b1 = src[i + 1u];
      if ((b1 & 0xC0u) != 0x80u) return 0;
      cp = ((uint32_t)(b0 & 0x1Fu) << 6) | (uint32_t)(b1 & 0x3Fu);
      i += 2u;
    } else if (b0 >= 0xE0u && b0 <= 0xEFu) {
      if (i + 2u >= len) return 0;
      uint8_t b1 = src[i + 1u], b2 = src[i + 2u];
      if ((b1 & 0xC0u) != 0x80u || (b2 & 0xC0u) != 0x80u) return 0;
      if (b0 == 0xE0u && b1 < 0xA0u) return 0;
      if (b0 == 0xEDu && b1 >= 0xA0u) return 0;
      cp = ((uint32_t)(b0 & 0x0Fu) << 12) | ((uint32_t)(b1 & 0x3Fu) << 6) | (uint32_t)(b2 & 0x3Fu);
      i += 3u;
    } else if (b0 >= 0xF0u && b0 <= 0xF4u) {
      if (i + 3u >= len) return 0;
      uint8_t b1 = src[i + 1u], b2 = src[i + 2u], b3 = src[i + 3u];
      if ((b1 & 0xC0u) != 0x80u || (b2 & 0xC0u) != 0x80u || (b3 & 0xC0u) != 0x80u) return 0;
      if (b0 == 0xF0u && b1 < 0x90u) return 0;
      if (b0 == 0xF4u && b1 > 0x8Fu) return 0;
      cp = ((uint32_t)(b0 & 0x07u) << 18) | ((uint32_t)(b1 & 0x3Fu) << 12) | ((uint32_t)(b2 & 0x3Fu) << 6) | (uint32_t)(b3 & 0x3Fu);
      i += 4u;
    } else {
      return 0;
    }
    if (cp <= 0xFFFFu) {
      buf[ulen++] = (uint16_t)cp;
    } else {
      cp -= 0x10000u;
      buf[ulen++] = (uint16_t)(0xD800u + (cp >> 10));
      buf[ulen++] = (uint16_t)(0xDC00u + (cp & 0x3FFu));
    }
  }
  if (out_str) {
    out_str->data = ulen > 0 ? buf : NULL;
    out_str->length = ulen;
  }
  return 1;
}

/* =========================================================================
 * @tynel/text (remaining 12)
 * ========================================================================= */

static TynelString tynel_text_pad_impl(TynelString s, double target_len, TynelString pad, int at_start) {
  int32_t max_len = tynel_to_int_clamped(target_len, 0, 33554432);
  if (max_len <= s.length || pad.length == 0) return s;
  int32_t fill = max_len - s.length;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)max_len * sizeof(uint16_t));
  int32_t pos = 0;
  if (!at_start) {
    memcpy(buf, s.data, (size_t)s.length * sizeof(uint16_t));
    pos = s.length;
  }
  for (int32_t i = 0; i < fill; i++) {
    buf[pos + i] = pad.data[i % pad.length];
  }
  if (at_start) {
    memcpy(buf + fill, s.data, (size_t)s.length * sizeof(uint16_t));
  }
  return (TynelString){ buf, max_len };
}

static TynelString tynel_text_pad_start(TynelString s, double target_len, TynelString pad) {
  return tynel_text_pad_impl(s, target_len, pad, 1);
}

static TynelString tynel_text_pad_end(TynelString s, double target_len, TynelString pad) {
  return tynel_text_pad_impl(s, target_len, pad, 0);
}

static TynelString tynel_text_replace(TynelString s, TynelString search, TynelString rep) {
  double idx_d = tynel_text_index_of(s, search);
  if (idx_d < 0.0) return s;
  int32_t idx = (int32_t)idx_d;
  int32_t total = s.length - search.length + rep.length;
  if (total <= 0) return (TynelString){ NULL, 0 };
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)total * sizeof(uint16_t));
  if (idx > 0) memcpy(buf, s.data, (size_t)idx * sizeof(uint16_t));
  if (rep.length > 0) memcpy(buf + idx, rep.data, (size_t)rep.length * sizeof(uint16_t));
  int32_t tail = s.length - idx - search.length;
  if (tail > 0) memcpy(buf + idx + rep.length, s.data + idx + search.length, (size_t)tail * sizeof(uint16_t));
  return (TynelString){ buf, total };
}

static TynelString tynel_text_replace_all(TynelString s, TynelString search, TynelString rep) {
  TynelStringBuilder* sb = tynel_text_sb_new();
  if (search.length == 0) {
    tynel_text_sb_append(sb, rep);
    for (int32_t i = 0; i < s.length; i++) {
      tynel_text_sb_append_char(sb, (double)s.data[i]);
      tynel_text_sb_append(sb, rep);
    }
    return tynel_text_sb_to_string(sb);
  }
  int32_t i = 0;
  while (i <= s.length - search.length) {
    if (memcmp(s.data + i, search.data, (size_t)search.length * sizeof(uint16_t)) == 0) {
      tynel_text_sb_append(sb, rep);
      i += search.length;
    } else {
      tynel_text_sb_append_char(sb, (double)s.data[i]);
      i++;
    }
  }
  while (i < s.length) {
    tynel_text_sb_append_char(sb, (double)s.data[i]);
    i++;
  }
  return tynel_text_sb_to_string(sb);
}

static TynelString tynel_text_to_lower_case(TynelString s) {
  if (s.length == 0) return s;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)s.length * sizeof(uint16_t));
  for (int32_t i = 0; i < s.length; i++) {
    uint16_t c = s.data[i];
    if (c >= 'A' && c <= 'Z') c = (uint16_t)(c + ('a' - 'A'));
    else if (c >= 0x00C0u && c <= 0x00D6u) c = (uint16_t)(c + 0x20u);
    else if (c >= 0x00D8u && c <= 0x00DEu) c = (uint16_t)(c + 0x20u);
    buf[i] = c;
  }
  return (TynelString){ buf, s.length };
}

static TynelString tynel_text_to_upper_case(TynelString s) {
  if (s.length == 0) return s;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)s.length * sizeof(uint16_t));
  for (int32_t i = 0; i < s.length; i++) {
    uint16_t c = s.data[i];
    if (c >= 'a' && c <= 'z') c = (uint16_t)(c - ('a' - 'A'));
    else if (c >= 0x00E0u && c <= 0x00F6u) c = (uint16_t)(c - 0x20u);
    else if (c >= 0x00F8u && c <= 0x00FEu) c = (uint16_t)(c - 0x20u);
    buf[i] = c;
  }
  return (TynelString){ buf, s.length };
}

static TynelSlice tynel_text_split_n(TynelString s, TynelString sep, double limit_d) {
  if (!isfinite(limit_d) || trunc(limit_d) != limit_d || limit_d < 0.0 || limit_d > 16777216.0) {
    tynel_data_error();
  }
  int32_t limit = (int32_t)limit_d;
  if (limit == 0) return (TynelSlice){ NULL, 0, 0 };
  if (sep.length == 0) {
    int32_t n = s.length < limit ? s.length : limit;
    TynelSlice out = { NULL, n, n };
    if (n > 0) {
      out.data = tynel_arena_alloc(&tynel_global_arena, (size_t)n * sizeof(TynelString));
      for (int32_t i = 0; i < n; i++) {
        ((TynelString*)out.data)[i] = tynel_text_sub_copy(s, i, i + 1);
      }
    }
    return out;
  }
  int32_t cap = 8;
  TynelString* items = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)cap * sizeof(TynelString));
  int32_t cnt = 0;
  int32_t start = 0;
  while (cnt < limit) {
    double next_d = tynel_text_index_of_from(s, sep, (double)start);
    if (next_d < 0.0) {
      if (cnt >= cap) {
        cap *= 2;
        TynelString* ni = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)cap * sizeof(TynelString));
        memcpy(ni, items, (size_t)cnt * sizeof(TynelString));
        items = ni;
      }
      items[cnt++] = tynel_text_sub_copy(s, start, s.length);
      break;
    }
    int32_t next = (int32_t)next_d;
    if (cnt >= cap) {
      cap *= 2;
      TynelString* ni = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)cap * sizeof(TynelString));
      memcpy(ni, items, (size_t)cnt * sizeof(TynelString));
      items = ni;
    }
    items[cnt++] = tynel_text_sub_copy(s, start, next);
    start = next + sep.length;
  }
  return (TynelSlice){ items, cnt, cap };
}

static TynelSlice tynel_text_split(TynelString s, TynelString sep) {
  return tynel_text_split_n(s, sep, 16777216.0);
}

static uint8_t tynel_text_parse_int_radix_raw(TynelString s, double radix_d, double* out_val, TynelString* out_err) {
  if (!isfinite(radix_d) || trunc(radix_d) != radix_d || radix_d < 2.0 || radix_d > 36.0) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("radix must be an integer in [2, 36]");
    return 0;
  }
  int radix = (int)radix_d;
  if (s.length == 0) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("empty integer string");
    return 0;
  }
  int32_t i = 0;
  int neg = 0;
  if (s.data[i] == '+') { i++; }
  else if (s.data[i] == '-') { neg = 1; i++; }
  if (i >= s.length) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("missing digits");
    return 0;
  }
  uint64_t acc = 0;
  const uint64_t max_safe = 9007199254740991ULL;
  for (; i < s.length; i++) {
    uint16_t c = s.data[i];
    int d = -1;
    if (c >= '0' && c <= '9') d = c - '0';
    else if (c >= 'a' && c <= 'z') d = c - 'a' + 10;
    else if (c >= 'A' && c <= 'Z') d = c - 'A' + 10;
    if (d < 0 || d >= radix) {
      *out_val = 0.0;
      *out_err = tynel_utf8_to_string("invalid digit for radix");
      return 0;
    }
    if (acc > (max_safe - (uint64_t)d) / (uint64_t)radix) {
      *out_val = 0.0;
      *out_err = tynel_utf8_to_string("integer exceeds safe integer range");
      return 0;
    }
    acc = acc * (uint64_t)radix + (uint64_t)d;
  }
  *out_val = neg ? -(double)acc : (double)acc;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_text_parse_number_raw(TynelString s, double* out_val, TynelString* out_err) {
  TynelString tr = tynel_text_trim(s);
  if (tr.length == 0) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("empty number string");
    return 0;
  }
  for (int32_t i = 0; i < tr.length; i++) {
    if (tr.data[i] >= 0x80u) {
      *out_val = 0.0;
      *out_err = tynel_utf8_to_string("non-ASCII character in number");
      return 0;
    }
  }
  char* cstr = (char*)tynel_string_to_utf8_cstr(tr, NULL);
  if (strcmp(cstr, "Infinity") == 0 || strcmp(cstr, "+Infinity") == 0) {
    *out_val = INFINITY;
    *out_err = (TynelString){ NULL, 0 };
    return 1;
  }
  if (strcmp(cstr, "-Infinity") == 0) {
    *out_val = -INFINITY;
    *out_err = (TynelString){ NULL, 0 };
    return 1;
  }
  if (strcmp(cstr, "NaN") == 0 || strcmp(cstr, "nan") == 0 || strcmp(cstr, "inf") == 0 || strcmp(cstr, "Inf") == 0) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("invalid number syntax");
    return 0;
  }
  errno = 0;
  char* endp = NULL;
  double v = strtod(cstr, &endp);
  if (endp == cstr || *endp != '\0' || errno == ERANGE || isnan(v)) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("invalid number syntax");
    return 0;
  }
  *out_val = v;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_text_utf16_offset_to_utf8_raw(TynelString s, double off_d, double* out_val, TynelString* out_err) {
  if (!isfinite(off_d) || trunc(off_d) != off_d || off_d < 0.0 || off_d > (double)s.length) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("UTF-16 offset out of bounds");
    return 0;
  }
  int32_t target = (int32_t)off_d;
  if (target > 0 && target < s.length) {
    uint16_t prev = s.data[target - 1], cur = s.data[target];
    if (prev >= 0xD800u && prev <= 0xDBFFu && cur >= 0xDC00u && cur <= 0xDFFFu) {
      *out_val = 0.0;
      *out_err = tynel_utf8_to_string("UTF-16 offset splits surrogate pair");
      return 0;
    }
  }
  *out_val = tynel_text_utf8_byte_len((TynelString){ s.data, target });
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_text_utf8_offset_to_utf16_raw(TynelString s, double off_d, double* out_val, TynelString* out_err) {
  double total_u8 = tynel_text_utf8_byte_len(s);
  if (!isfinite(off_d) || trunc(off_d) != off_d || off_d < 0.0 || off_d > total_u8) {
    *out_val = 0.0;
    *out_err = tynel_utf8_to_string("UTF-8 offset out of bounds");
    return 0;
  }
  size_t target = (size_t)off_d;
  size_t u8 = 0;
  int32_t i = 0;
  while (u8 < target && i < s.length) {
    uint32_t cp = s.data[i];
    size_t step_u8 = 0;
    int32_t step_u16 = 1;
    if (cp >= 0xD800u && cp <= 0xDBFFu && i + 1 < s.length && s.data[i + 1] >= 0xDC00u && s.data[i + 1] <= 0xDFFFu) {
      step_u8 = 4u;
      step_u16 = 2;
    } else if (cp < 0x80u) step_u8 = 1u;
    else if (cp < 0x800u) step_u8 = 2u;
    else step_u8 = 3u;
    if (u8 + step_u8 > target) {
      *out_val = 0.0;
      *out_err = tynel_utf8_to_string("UTF-8 offset splits multi-byte character");
      return 0;
    }
    u8 += step_u8;
    i += step_u16;
  }
  *out_val = (double)i;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

/* =========================================================================
 * @tynel/bytes (remaining 2) & @tynel/encoding (14)
 * ========================================================================= */

static int tynel_hex_nibble(uint16_t c) {
  if (c >= '0' && c <= '9') return c - '0';
  if (c >= 'a' && c <= 'f') return c - 'a' + 10;
  if (c >= 'A' && c <= 'F') return c - 'A' + 10;
  return -1;
}

static uint8_t tynel_bytes_from_hex_raw(TynelString s, TynelBytes** out_val, TynelString* out_err) {
  if (s.length % 2 != 0) {
    *out_val = NULL;
    *out_err = tynel_utf8_to_string("hex string must have even length");
    return 0;
  }
  int32_t blen = s.length / 2;
  TynelBytes* b = tynel_bytes_alloc_len(blen);
  for (int32_t i = 0; i < blen; i++) {
    int hi = tynel_hex_nibble(s.data[i * 2]);
    int lo = tynel_hex_nibble(s.data[i * 2 + 1]);
    if (hi < 0 || lo < 0) {
      *out_val = NULL;
      *out_err = tynel_utf8_to_string("invalid hex character");
      return 0;
    }
    b->data[i] = (uint8_t)((hi << 4) | lo);
  }
  *out_val = b;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_bytes_to_utf8_raw(TynelBytes* b, TynelString* out_val, TynelString* out_err) {
  if (!b) tynel_data_error();
  if (!tynel_utf8_valid_and_decode(b->data, (size_t)b->length, out_val)) {
    *out_val = (TynelString){ NULL, 0 };
    *out_err = tynel_utf8_to_string("invalid UTF-8 byte sequence");
    return 0;
  }
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static TynelString tynel_encoding_base64_encode_impl(TynelBytes* b, const char* alpha, int pad) {
  if (!b) tynel_data_error();
  if (b->length == 0) return (TynelString){ NULL, 0 };
  int32_t n = b->length;
  int32_t out_len = pad ? ((n + 2) / 3) * 4 : ((n * 4 + 2) / 3);
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)out_len * sizeof(uint16_t));
  int32_t pos = 0;
  for (int32_t i = 0; i < n; i += 3) {
    uint32_t a = b->data[i];
    uint32_t c2 = (i + 1 < n) ? b->data[i + 1] : 0u;
    uint32_t c3 = (i + 2 < n) ? b->data[i + 2] : 0u;
    uint32_t tri = (a << 16) | (c2 << 8) | c3;
    buf[pos++] = (uint16_t)(unsigned char)alpha[(tri >> 18) & 0x3Fu];
    buf[pos++] = (uint16_t)(unsigned char)alpha[(tri >> 12) & 0x3Fu];
    if (i + 1 < n) buf[pos++] = (uint16_t)(unsigned char)alpha[(tri >> 6) & 0x3Fu];
    else if (pad) buf[pos++] = '=';
    if (i + 2 < n) buf[pos++] = (uint16_t)(unsigned char)alpha[tri & 0x3Fu];
    else if (pad) buf[pos++] = '=';
  }
  return (TynelString){ buf, pos };
}

static TynelString tynel_encoding_base64_encode(TynelBytes* b) {
  return tynel_encoding_base64_encode_impl(b, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/", 1);
}

static TynelString tynel_encoding_base64_url_encode(TynelBytes* b) {
  return tynel_encoding_base64_encode_impl(b, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", 0);
}

static int tynel_b64_val(uint16_t c, int url) {
  if (c >= 'A' && c <= 'Z') return c - 'A';
  if (c >= 'a' && c <= 'z') return c - 'a' + 26;
  if (c >= '0' && c <= '9') return c - '0' + 52;
  if (!url && c == '+') return 62;
  if (!url && c == '/') return 63;
  if (url && c == '-') return 62;
  if (url && c == '_') return 63;
  return -1;
}

static uint8_t tynel_encoding_base64_decode_impl(TynelString s, int url, TynelBytes** out_val, TynelString* out_err) {
  if (s.length == 0) {
    *out_val = tynel_bytes_alloc_len(0);
    *out_err = (TynelString){ NULL, 0 };
    return 1;
  }
  int has_pad = 0;
  for (int32_t i = 0; i < s.length; i++) {
    if (s.data[i] == '=') { has_pad = 1; break; }
  }
  if ((!url || has_pad) && (s.length % 4 != 0)) {
    *out_val = NULL;
    *out_err = tynel_utf8_to_string("invalid base64 length");
    return 0;
  }
  if (s.length % 4 == 1) {
    *out_val = NULL;
    *out_err = tynel_utf8_to_string("invalid base64 length");
    return 0;
  }
  int32_t pad = 0;
  if (has_pad) {
    if (s.data[s.length - 1] == '=') pad++;
    if (s.length >= 2 && s.data[s.length - 2] == '=') pad++;
    for (int32_t i = 0; i < s.length - pad; i++) {
      if (s.data[i] == '=') {
        *out_val = NULL;
        *out_err = tynel_utf8_to_string("unexpected '=' in base64");
        return 0;
      }
    }
  }
  int32_t eff_len = s.length - pad;
  int32_t full_groups = eff_len / 4;
  int32_t rem = eff_len % 4;
  int32_t out_len = full_groups * 3 + (rem == 2 ? 1 : (rem == 3 ? 2 : 0));
  TynelBytes* b = tynel_bytes_alloc_len(out_len);
  int32_t pos = 0;
  int32_t i = 0;
  for (int32_t g = 0; g < full_groups; g++, i += 4) {
    int v0 = tynel_b64_val(s.data[i], url), v1 = tynel_b64_val(s.data[i + 1], url);
    int v2 = tynel_b64_val(s.data[i + 2], url), v3 = tynel_b64_val(s.data[i + 3], url);
    if (v0 < 0 || v1 < 0 || v2 < 0 || v3 < 0) {
      *out_val = NULL;
      *out_err = tynel_utf8_to_string("invalid base64 character");
      return 0;
    }
    uint32_t tri = ((uint32_t)v0 << 18) | ((uint32_t)v1 << 12) | ((uint32_t)v2 << 6) | (uint32_t)v3;
    b->data[pos++] = (uint8_t)(tri >> 16);
    b->data[pos++] = (uint8_t)((tri >> 8) & 0xFFu);
    b->data[pos++] = (uint8_t)(tri & 0xFFu);
  }
  if (rem == 2) {
    int v0 = tynel_b64_val(s.data[i], url), v1 = tynel_b64_val(s.data[i + 1], url);
    if (v0 < 0 || v1 < 0 || (v1 & 0x0Fu) != 0) {
      *out_val = NULL;
      *out_err = tynel_utf8_to_string("invalid trailing base64 bits");
      return 0;
    }
    b->data[pos++] = (uint8_t)(((uint32_t)v0 << 2) | ((uint32_t)v1 >> 4));
  } else if (rem == 3) {
    int v0 = tynel_b64_val(s.data[i], url), v1 = tynel_b64_val(s.data[i + 1], url), v2 = tynel_b64_val(s.data[i + 2], url);
    if (v0 < 0 || v1 < 0 || v2 < 0 || (v2 & 0x03u) != 0) {
      *out_val = NULL;
      *out_err = tynel_utf8_to_string("invalid trailing base64 bits");
      return 0;
    }
    uint32_t tri = ((uint32_t)v0 << 10) | ((uint32_t)v1 << 4) | ((uint32_t)v2 >> 2);
    b->data[pos++] = (uint8_t)(tri >> 8);
    b->data[pos++] = (uint8_t)(tri & 0xFFu);
  }
  *out_val = b;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_encoding_base64_decode_raw(TynelString s, TynelBytes** out_val, TynelString* out_err) {
  return tynel_encoding_base64_decode_impl(s, 0, out_val, out_err);
}

static uint8_t tynel_encoding_base64_url_decode_raw(TynelString s, TynelBytes** out_val, TynelString* out_err) {
  return tynel_encoding_base64_decode_impl(s, 1, out_val, out_err);
}

static TynelString tynel_encoding_hex_encode(TynelBytes* b) { return tynel_bytes_bytes_to_hex(b); }
static uint8_t tynel_encoding_hex_decode_raw(TynelString s, TynelBytes** out_val, TynelString* out_err) {
  return tynel_bytes_from_hex_raw(s, out_val, out_err);
}
static TynelBytes* tynel_encoding_utf8_encode(TynelString s) { return tynel_bytes_bytes_from_utf8(s); }
static uint8_t tynel_encoding_utf8_decode_raw(TynelBytes* b, TynelString* out_val, TynelString* out_err) {
  return tynel_bytes_to_utf8_raw(b, out_val, out_err);
}

static int tynel_is_unreserved_rfc3986(uint8_t c) {
  return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
         c == '-' || c == '_' || c == '.' || c == '~';
}

static TynelString tynel_encoding_url_encode_impl(TynelString s, int space_plus) {
  static const char hex_up[] = "0123456789ABCDEF";
  size_t u8len = 0;
  uint8_t* u8 = tynel_string_to_utf8_cstr(s, &u8len);
  TynelStringBuilder* sb = tynel_text_sb_with_capacity((double)(u8len * 3u));
  for (size_t i = 0; i < u8len; i++) {
    uint8_t c = u8[i];
    if (tynel_is_unreserved_rfc3986(c)) {
      tynel_text_sb_append_char(sb, (double)c);
    } else if (space_plus && c == ' ') {
      tynel_text_sb_append_char(sb, (double)'+');
    } else {
      tynel_text_sb_append_char(sb, (double)'%');
      tynel_text_sb_append_char(sb, (double)hex_up[c >> 4]);
      tynel_text_sb_append_char(sb, (double)hex_up[c & 0x0Fu]);
    }
  }
  return tynel_text_sb_to_string(sb);
}

static TynelString tynel_encoding_url_encode_component(TynelString s) { return tynel_encoding_url_encode_impl(s, 0); }
static TynelString tynel_encoding_url_encode_query(TynelString s) { return tynel_encoding_url_encode_impl(s, 1); }

static uint8_t tynel_encoding_url_decode_impl(TynelString s, int plus_space, TynelString* out_val, TynelString* out_err) {
  size_t u8len = 0;
  uint8_t* u8 = tynel_string_to_utf8_cstr(s, &u8len);
  uint8_t* dec = (uint8_t*)tynel_arena_alloc(&tynel_global_arena, u8len + 1u);
  size_t dlen = 0;
  for (size_t i = 0; i < u8len; i++) {
    uint8_t c = u8[i];
    if (c == '%') {
      if (i + 2u >= u8len) {
        *out_val = (TynelString){ NULL, 0 };
        *out_err = tynel_utf8_to_string("truncated percent escape");
        return 0;
      }
      int hi = tynel_hex_nibble(u8[i + 1u]), lo = tynel_hex_nibble(u8[i + 2u]);
      if (hi < 0 || lo < 0) {
        *out_val = (TynelString){ NULL, 0 };
        *out_err = tynel_utf8_to_string("invalid percent escape");
        return 0;
      }
      dec[dlen++] = (uint8_t)((hi << 4) | lo);
      i += 2u;
    } else if (plus_space && c == '+') {
      dec[dlen++] = ' ';
    } else {
      dec[dlen++] = c;
    }
  }
  if (!tynel_utf8_valid_and_decode(dec, dlen, out_val)) {
    *out_val = (TynelString){ NULL, 0 };
    *out_err = tynel_utf8_to_string("decoded percent bytes are not valid UTF-8");
    return 0;
  }
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_encoding_url_decode_component_raw(TynelString s, TynelString* out_val, TynelString* out_err) {
  return tynel_encoding_url_decode_impl(s, 0, out_val, out_err);
}

static uint8_t tynel_encoding_url_decode_query_raw(TynelString s, TynelString* out_val, TynelString* out_err) {
  return tynel_encoding_url_decode_impl(s, 1, out_val, out_err);
}

/* =========================================================================
 * @tynel/path (remaining 3: relative, parse, format)
 * ========================================================================= */

static TynelString tynel_path_relative(TynelString from, TynelString to) {
  TynelString fn = tynel_path_normalize(from);
  TynelString tn = tynel_path_normalize(to);
  if (tynel_str_eq(fn, tn)) return tynel_ascii_to_string(".");
  TynelSlice fsegs = tynel_text_split(fn, tynel_ascii_to_string("/"));
  TynelSlice tsegs = tynel_text_split(tn, tynel_ascii_to_string("/"));
  TynelString* fa = (TynelString*)fsegs.data;
  TynelString* ta = (TynelString*)tsegs.data;
  int32_t fi0 = (fn.length > 0 && fn.data[0] == '/') ? 1 : 0;
  int32_t ti0 = (tn.length > 0 && tn.data[0] == '/') ? 1 : 0;
  if (fi0 != ti0) return tn;
  if (fsegs.length == 1 && fa[0].length == 1 && fa[0].data[0] == '.') fsegs.length = 0;
  if (tsegs.length == 1 && ta[0].length == 1 && ta[0].data[0] == '.') tsegs.length = 0;
  int32_t common = 0;
  while (fi0 + common < fsegs.length && ti0 + common < tsegs.length &&
         tynel_str_eq(fa[fi0 + common], ta[ti0 + common])) {
    common++;
  }
  TynelStringBuilder* sb = tynel_text_sb_new();
  int first = 1;
  for (int32_t i = fi0 + common; i < fsegs.length; i++) {
    if (fsegs.length == 1 && fa[0].length == 0) break;
    if (fa[i].length == 0) continue;
    if (!first) tynel_text_sb_append_char(sb, (double)'/');
    tynel_text_sb_append(sb, tynel_ascii_to_string(".."));
    first = 0;
  }
  for (int32_t i = ti0 + common; i < tsegs.length; i++) {
    if (ta[i].length == 0) continue;
    if (!first) tynel_text_sb_append_char(sb, (double)'/');
    tynel_text_sb_append(sb, ta[i]);
    first = 0;
  }
  if (first) return tynel_ascii_to_string(".");
  return tynel_text_sb_to_string(sb);
}

/* =========================================================================
 * @tynel/time (all 9)
 * ========================================================================= */

static double tynel_time_proc_start_ns = -1.0;

static double tynel_time_now_ns_mono(void) {
#ifdef _WIN32
  LARGE_INTEGER freq, cnt;
  QueryPerformanceFrequency(&freq);
  QueryPerformanceCounter(&cnt);
  return ((double)cnt.QuadPart * 1e9) / (double)freq.QuadPart;
#else
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1e9 + (double)ts.tv_nsec;
#endif
}

static double tynel_time_monotonic_ns(void) {
  double now = tynel_time_now_ns_mono();
  if (tynel_time_proc_start_ns < 0.0) {
    tynel_time_proc_start_ns = now;
    return 0.0;
  }
  double diff = now - tynel_time_proc_start_ns;
  return diff < 0.0 ? 0.0 : diff;
}

static double tynel_time_monotonic_ms(void) {
  return tynel_time_monotonic_ns() / 1e6;
}

static double tynel_time_now_unix_ms(void) {
#ifdef _WIN32
  FILETIME ft;
  GetSystemTimeAsFileTime(&ft);
  uint64_t t = ((uint64_t)ft.dwHighDateTime << 32) | (uint64_t)ft.dwLowDateTime;
  return (double)((int64_t)(t / 10000ULL) - 11644473600000LL);
#else
  struct timespec ts;
  clock_gettime(CLOCK_REALTIME, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)(ts.tv_nsec / 1000000L);
#endif
}

static double tynel_time_now_unix_sec(void) {
  return floor(tynel_time_now_unix_ms() / 1000.0);
}

static void tynel_time_sleep_ms(double ms) {
  if (isnan(ms) || isinf(ms) || ms < 0.0 || ms > 9223372036854.0) {
    tynel_data_error();
  }
  if (ms == 0.0) return;
#ifdef _WIN32
  Sleep((DWORD)ms);
#else
  uint64_t ns_total = (uint64_t)(ms * 1e6);
  struct timespec req;
  req.tv_sec = (time_t)(ns_total / 1000000000ULL);
  req.tv_nsec = (long)(ns_total % 1000000000ULL);
  while (nanosleep(&req, &req) == -1 && errno == EINTR) {}
#endif
}

static int tynel_is_leap_year(int64_t y) {
  return ((y % 4 == 0 && y % 100 != 0) || (y % 400 == 0)) ? 1 : 0;
}

static int tynel_days_in_month(int64_t y, int mo) {
  static const int md[13] = {0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31};
  if (mo == 2 && tynel_is_leap_year(y)) return 29;
  return (mo >= 1 && mo <= 12) ? md[mo] : 0;
}

/* Howard Hinnant civil-from-days / days-from-civil algorithm (exact for 0000..9999) */
static int64_t tynel_days_from_civil(int64_t y, int m, int d) {
  y -= (m <= 2) ? 1 : 0;
  int64_t era = (y >= 0 ? y : y - 399) / 400;
  int64_t yoe = y - era * 400;
  int64_t doy = (153 * (m + (m > 2 ? -3 : 9)) + 2) / 5 + d - 1;
  int64_t doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
  return era * 146097 + doe - 719468;
}

static void tynel_civil_from_days(int64_t z, int* out_y, int* out_m, int* out_d, int* out_wday) {
  int64_t wd = (z + 4) % 7;
  if (wd < 0) wd += 7;
  *out_wday = (int)wd;
  z += 719468;
  int64_t era = (z >= 0 ? z : z - 146096) / 146097;
  int64_t doe = z - era * 146097;
  int64_t yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
  int64_t y = yoe + era * 400;
  int64_t doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
  int64_t mp = (5 * doy + 2) / 153;
  int64_t d = doy - (153 * mp + 2) / 5 + 1;
  int64_t m = mp + (mp < 10 ? 3 : -9);
  y += (m <= 2) ? 1 : 0;
  *out_y = (int)y;
  *out_m = (int)m;
  *out_d = (int)d;
}

static uint8_t tynel_time_clip_utc_ms(double unix_ms, int64_t* out_ms, TynelString* out_err) {
  if (isnan(unix_ms) || isinf(unix_ms)) {
    *out_err = tynel_utf8_to_string("timestamp must be finite");
    return 0;
  }
  double tr = trunc(unix_ms);
  if (tr < -62167219200000.0 || tr > 253402300799999.0) {
    *out_err = tynel_utf8_to_string("timestamp out of [0000..9999] UTC range");
    return 0;
  }
  *out_ms = (int64_t)tr;
  return 1;
}

static uint8_t tynel_time_to_utc_raw(
    double unix_ms,
    double* out_y, double* out_mo, double* out_d,
    double* out_h, double* out_mi, double* out_s,
    double* out_ms, double* out_wd, TynelString* out_err) {
  int64_t ms = 0;
  if (!tynel_time_clip_utc_ms(unix_ms, &ms, out_err)) return 0;
  int64_t sec = ms / 1000;
  int64_t rem_ms = ms % 1000;
  if (rem_ms < 0) { rem_ms += 1000; sec -= 1; }
  int64_t days = sec / 86400;
  int64_t rem_sec = sec % 86400;
  if (rem_sec < 0) { rem_sec += 86400; days -= 1; }
  int y = 0, mo = 0, d = 0, wd = 0;
  tynel_civil_from_days(days, &y, &mo, &d, &wd);
  *out_y = (double)y;
  *out_mo = (double)mo;
  *out_d = (double)d;
  *out_h = (double)(rem_sec / 3600);
  *out_mi = (double)((rem_sec % 3600) / 60);
  *out_s = (double)(rem_sec % 60);
  *out_ms = (double)rem_ms;
  *out_wd = (double)wd;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_time_from_utc_raw(
    double y_d, double mo_d, double d_d,
    double h_d, double mi_d, double s_d, double ms_d,
    double* out_ms, TynelString* out_err) {
  double vals[7] = { y_d, mo_d, d_d, h_d, mi_d, s_d, ms_d };
  int lo[7] = { 0, 1, 1, 0, 0, 0, 0 };
  int hi[7] = { 9999, 12, 31, 23, 59, 59, 999 };
  int iv[7];
  for (int i = 0; i < 7; i++) {
    if (!isfinite(vals[i]) || trunc(vals[i]) != vals[i] || vals[i] < (double)lo[i] || vals[i] > (double)hi[i]) {
      *out_ms = 0.0;
      *out_err = tynel_utf8_to_string("UTC date-time component out of range");
      return 0;
    }
    iv[i] = (int)vals[i];
  }
  if (iv[2] > tynel_days_in_month(iv[0], iv[1])) {
    *out_ms = 0.0;
    *out_err = tynel_utf8_to_string("day exceeds days in month");
    return 0;
  }
  int64_t days = tynel_days_from_civil(iv[0], iv[1], iv[2]);
  int64_t total_ms = ((days * 86400LL + (int64_t)iv[3] * 3600LL + (int64_t)iv[4] * 60LL + (int64_t)iv[5]) * 1000LL) + (int64_t)iv[6];
  *out_ms = (double)total_ms;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static uint8_t tynel_time_format_utc_iso_raw(double unix_ms, TynelString* out_str, TynelString* out_err) {
  double y, mo, d, h, mi, s, ms, wd;
  if (!tynel_time_to_utc_raw(unix_ms, &y, &mo, &d, &h, &mi, &s, &ms, &wd, out_err)) {
    *out_str = (TynelString){ NULL, 0 };
    return 0;
  }
  char buf[32];
  snprintf(buf, sizeof(buf), "%04d-%02d-%02dT%02d:%02d:%02d.%03dZ",
           (int)y, (int)mo, (int)d, (int)h, (int)mi, (int)s, (int)ms);
  *out_str = tynel_ascii_to_string(buf);
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}

static int tynel_parse_digits_u16(const uint16_t* u, int32_t start, int32_t count, int* out) {
  int v = 0;
  for (int32_t i = 0; i < count; i++) {
    uint16_t c = u[start + i];
    if (c < '0' || c > '9') return 0;
    v = v * 10 + (int)(c - '0');
  }
  *out = v;
  return 1;
}

static uint8_t tynel_time_parse_utc_iso_raw(TynelString text, double* out_ms, TynelString* out_err) {
  if (text.length < 20) {
    *out_ms = 0.0;
    *out_err = tynel_utf8_to_string("invalid RFC 3339 / ISO-8601 timestamp");
    return 0;
  }
  for (int32_t i = 0; i < text.length; i++) {
    if (text.data[i] >= 0x80u) {
      *out_ms = 0.0;
      *out_err = tynel_utf8_to_string("non-ASCII character in timestamp");
      return 0;
    }
  }
  const uint16_t* u = text.data;
  if (u[4] != '-' || u[7] != '-' || u[10] != 'T' || u[13] != ':' || u[16] != ':') {
    *out_ms = 0.0;
    *out_err = tynel_utf8_to_string("invalid ISO-8601 separator layout");
    return 0;
  }
  int y, mo, d, h, mi, s;
  if (!tynel_parse_digits_u16(u, 0, 4, &y) ||
      !tynel_parse_digits_u16(u, 5, 2, &mo) || mo < 1 || mo > 12 ||
      !tynel_parse_digits_u16(u, 8, 2, &d) || d < 1 || d > tynel_days_in_month(y, mo) ||
      !tynel_parse_digits_u16(u, 11, 2, &h) || h > 23 ||
      !tynel_parse_digits_u16(u, 14, 2, &mi) || mi > 59 ||
      !tynel_parse_digits_u16(u, 17, 2, &s) || s > 59) {
    *out_ms = 0.0;
    *out_err = tynel_utf8_to_string("invalid date/time component");
    return 0;
  }
  int32_t pos = 19;
  int ms = 0;
  if (pos < text.length && u[pos] == '.') {
    pos++;
    int32_t frac_start = pos;
    while (pos < text.length && u[pos] >= '0' && u[pos] <= '9') pos++;
    int32_t flen = pos - frac_start;
    if (flen < 1 || flen > 9) {
      *out_ms = 0.0;
      *out_err = tynel_utf8_to_string("fractional seconds must be 1..9 digits");
      return 0;
    }
    int mul = 100;
    for (int32_t i = 0; i < flen && i < 3; i++) {
      ms += (int)(u[frac_start + i] - '0') * mul;
      mul /= 10;
    }
  }
  if (pos >= text.length) {
    *out_ms = 0.0;
    *out_err = tynel_utf8_to_string("missing timezone suffix");
    return 0;
  }
  int64_t off_sec = 0;
  if (u[pos] == 'Z') {
    if (pos + 1 != text.length) {
      *out_ms = 0.0;
      *out_err = tynel_utf8_to_string("trailing characters after Z");
      return 0;
    }
  } else if (u[pos] == '+' || u[pos] == '-') {
    int oh, om;
    if (pos + 6 != text.length || u[pos + 3] != ':' ||
        !tynel_parse_digits_u16(u, pos + 1, 2, &oh) || oh > 23 ||
        !tynel_parse_digits_u16(u, pos + 4, 2, &om) || om > 59) {
      *out_ms = 0.0;
      *out_err = tynel_utf8_to_string("invalid timezone offset");
      return 0;
    }
    off_sec = (int64_t)(oh * 3600 + om * 60);
    if (u[pos] == '-') off_sec = -off_sec;
  } else {
    *out_ms = 0.0;
    *out_err = tynel_utf8_to_string("unknown timezone suffix");
    return 0;
  }
  int64_t days = tynel_days_from_civil(y, mo, d);
  int64_t utc_ms = ((days * 86400LL + (int64_t)h * 3600LL + (int64_t)mi * 60LL + (int64_t)s) * 1000LL) + (int64_t)ms - off_sec * 1000LL;
  if (utc_ms < -62167219200000LL || utc_ms > 253402300799999LL) {
    *out_ms = 0.0;
    *out_err = tynel_utf8_to_string("parsed UTC timestamp out of [0000..9999] range");
    return 0;
  }
  *out_ms = (double)utc_ms;
  *out_err = (TynelString){ NULL, 0 };
  return 1;
}
