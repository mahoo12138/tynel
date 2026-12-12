/* Tynel C99 Native ABI v1 extended runtime helpers (@tynel/text StringBuilder, @tynel/bytes, @tynel/crypto, @tynel/path) */

/* @tynel/text StringBuilder */
static TynelStringBuilder* tynel_text_sb_with_capacity(double cap) {
  if (!isfinite(cap) || trunc(cap) != cap || cap < 0.0 || cap > 33554432.0) {
    tynel_data_error();
  }
  TynelStringBuilder* sb = (TynelStringBuilder*)tynel_alloc(sizeof(TynelStringBuilder), 0);
  int32_t c = (int32_t)cap;
  if (c > 0) {
    sb->data = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)c * sizeof(uint16_t));
    sb->capacity = c;
  }
  return sb;
}

static TynelStringBuilder* tynel_text_sb_new(void) {
  return tynel_text_sb_with_capacity(0.0);
}

static void tynel_sb_reserve(TynelStringBuilder* sb, int32_t need) {
  if (!sb) tynel_data_error();
  if (need <= sb->capacity) return;
  int32_t nc = sb->capacity > 0 ? sb->capacity * 2 : 16;
  while (nc < need) nc *= 2;
  uint16_t* nbuf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)nc * sizeof(uint16_t));
  if (sb->length > 0 && sb->data) {
    memcpy(nbuf, sb->data, (size_t)sb->length * sizeof(uint16_t));
  }
  sb->data = nbuf;
  sb->capacity = nc;
}

static void tynel_text_sb_append(TynelStringBuilder* sb, TynelString s) {
  if (!sb) tynel_data_error();
  if (s.length <= 0) return;
  tynel_sb_reserve(sb, sb->length + s.length);
  memcpy(sb->data + sb->length, s.data, (size_t)s.length * sizeof(uint16_t));
  sb->length += s.length;
}

static void tynel_text_sb_append_char(TynelStringBuilder* sb, double code) {
  if (!sb) tynel_data_error();
  tynel_sb_reserve(sb, sb->length + 1);
  sb->data[sb->length++] = (uint16_t)(tynel_to_u32(code) & 0xFFFFu);
}

static double tynel_text_sb_len(TynelStringBuilder* sb) {
  if (!sb) tynel_data_error();
  return (double)sb->length;
}

static void tynel_text_sb_clear(TynelStringBuilder* sb) {
  if (!sb) tynel_data_error();
  sb->length = 0;
}

static TynelString tynel_text_sb_to_string(TynelStringBuilder* sb) {
  if (!sb) tynel_data_error();
  if (sb->length <= 0) return (TynelString){ NULL, 0 };
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)sb->length * sizeof(uint16_t));
  memcpy(buf, sb->data, (size_t)sb->length * sizeof(uint16_t));
  return (TynelString){ buf, sb->length };
}

/* @tynel/bytes */
#define TYNEL_MAX_BYTES (64 * 1024 * 1024)

static TynelBytes* tynel_bytes_alloc_len(int32_t len) {
  if (len < 0 || len > TYNEL_MAX_BYTES) tynel_data_error();
  TynelBytes* b = (TynelBytes*)tynel_alloc(sizeof(TynelBytes), 0);
  b->length = len;
  b->capacity = len;
  if (len > 0) {
    b->data = (uint8_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)len);
  }
  return b;
}

static TynelBytes* tynel_bytes_bytes_new(double n) {
  if (!isfinite(n) || trunc(n) != n || n < 0.0 || n > (double)TYNEL_MAX_BYTES) {
    tynel_data_error();
  }
  return tynel_bytes_alloc_len((int32_t)n);
}

static TynelBytes* tynel_bytes_bytes_from_utf8(TynelString s) {
  int32_t blen = (int32_t)tynel_text_utf8_byte_len(s);
  TynelBytes* b = tynel_bytes_alloc_len(blen);
  int32_t pos = 0;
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
      b->data[pos++] = (uint8_t)cp;
    } else if (cp < 0x800u) {
      b->data[pos++] = (uint8_t)(0xC0u | (cp >> 6));
      b->data[pos++] = (uint8_t)(0x80u | (cp & 0x3Fu));
    } else if (cp < 0x10000u) {
      b->data[pos++] = (uint8_t)(0xE0u | (cp >> 12));
      b->data[pos++] = (uint8_t)(0x80u | ((cp >> 6) & 0x3Fu));
      b->data[pos++] = (uint8_t)(0x80u | (cp & 0x3Fu));
    } else {
      b->data[pos++] = (uint8_t)(0xF0u | (cp >> 18));
      b->data[pos++] = (uint8_t)(0x80u | ((cp >> 12) & 0x3Fu));
      b->data[pos++] = (uint8_t)(0x80u | ((cp >> 6) & 0x3Fu));
      b->data[pos++] = (uint8_t)(0x80u | (cp & 0x3Fu));
    }
  }
  return b;
}

static TynelString tynel_bytes_bytes_to_hex(TynelBytes* b) {
  if (!b) tynel_data_error();
  if (b->length <= 0) return (TynelString){ NULL, 0 };
  static const char hex[] = "0123456789abcdef";
  int32_t total = b->length * 2;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)total * sizeof(uint16_t));
  for (int32_t i = 0; i < b->length; i++) {
    uint8_t v = b->data[i];
    buf[i * 2] = (uint16_t)hex[v >> 4];
    buf[i * 2 + 1] = (uint16_t)hex[v & 0x0Fu];
  }
  return (TynelString){ buf, total };
}

static double tynel_bytes_bytes_len(TynelBytes* b) {
  if (!b) tynel_data_error();
  return (double)b->length;
}

static double tynel_bytes_bytes_get(TynelBytes* b, double idx) {
  if (!b) tynel_data_error();
  int32_t i = tynel_check_index(idx, b->length);
  return (double)b->data[i];
}

static uint8_t tynel_check_byte(double v) {
  if (!isfinite(v) || trunc(v) != v || v < 0.0 || v > 255.0) tynel_data_error();
  return (uint8_t)v;
}

static void tynel_bytes_bytes_set(TynelBytes* b, double idx, double v) {
  if (!b) tynel_data_error();
  int32_t i = tynel_check_index(idx, b->length);
  b->data[i] = tynel_check_byte(v);
}

static TynelBytes* tynel_bytes_bytes_slice(TynelBytes* b, double start, double end) {
  if (!b) tynel_data_error();
  int32_t a = tynel_slice_idx(start, b->length);
  int32_t e = tynel_slice_idx(end, b->length);
  if (e <= a) return tynel_bytes_alloc_len(0);
  TynelBytes* out = tynel_bytes_alloc_len(e - a);
  memcpy(out->data, b->data + a, (size_t)(e - a));
  return out;
}

static double tynel_bytes_bytes_append(TynelBytes* b, double v) {
  if (!b) tynel_data_error();
  uint8_t bv = tynel_check_byte(v);
  if (b->length + 1 > TYNEL_MAX_BYTES) tynel_data_error();
  if (b->length >= b->capacity) {
    int32_t nc = b->capacity > 0 ? b->capacity * 2 : 16;
    if (nc > TYNEL_MAX_BYTES) nc = TYNEL_MAX_BYTES;
    uint8_t* nd = (uint8_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)nc);
    if (b->length > 0 && b->data) memcpy(nd, b->data, (size_t)b->length);
    b->data = nd;
    b->capacity = nc;
  }
  b->data[b->length++] = bv;
  return (double)b->length;
}

static TynelBytes* tynel_bytes_bytes_concat(TynelBytes* a, TynelBytes* b) {
  if (!a || !b) tynel_data_error();
  int32_t total = a->length + b->length;
  TynelBytes* out = tynel_bytes_alloc_len(total);
  if (a->length > 0) memcpy(out->data, a->data, (size_t)a->length);
  if (b->length > 0) memcpy(out->data + a->length, b->data, (size_t)b->length);
  return out;
}

static uint8_t tynel_bytes_bytes_equal(TynelBytes* a, TynelBytes* b) {
  if (!a || !b) tynel_data_error();
  if (a->length != b->length) return 0;
  if (a->length == 0) return 1;
  return memcmp(a->data, b->data, (size_t)a->length) == 0 ? 1 : 0;
}

static int32_t tynel_check_u32_offset(double off, int32_t len) {
  if (!isfinite(off) || trunc(off) != off || off < 0.0 || off + 4.0 > (double)len) {
    tynel_data_error();
  }
  return (int32_t)off;
}

static uint32_t tynel_check_u32_val(double v) {
  if (!isfinite(v) || trunc(v) != v || v < 0.0 || v > 4294967295.0) tynel_data_error();
  return (uint32_t)v;
}

static double tynel_bytes_bytes_read_u32_le(TynelBytes* b, double off) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u32_offset(off, b->length);
  uint32_t u = (uint32_t)b->data[o] | ((uint32_t)b->data[o + 1] << 8) | ((uint32_t)b->data[o + 2] << 16) | ((uint32_t)b->data[o + 3] << 24);
  return (double)u;
}

static void tynel_bytes_bytes_write_u32_le(TynelBytes* b, double off, double v) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u32_offset(off, b->length);
  uint32_t u = tynel_check_u32_val(v);
  b->data[o] = (uint8_t)(u & 0xFFu);
  b->data[o + 1] = (uint8_t)((u >> 8) & 0xFFu);
  b->data[o + 2] = (uint8_t)((u >> 16) & 0xFFu);
  b->data[o + 3] = (uint8_t)((u >> 24) & 0xFFu);
}

static double tynel_bytes_bytes_read_u32_be(TynelBytes* b, double off) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u32_offset(off, b->length);
  uint32_t u = ((uint32_t)b->data[o] << 24) | ((uint32_t)b->data[o + 1] << 16) | ((uint32_t)b->data[o + 2] << 8) | (uint32_t)b->data[o + 3];
  return (double)u;
}

static void tynel_bytes_bytes_write_u32_be(TynelBytes* b, double off, double v) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u32_offset(off, b->length);
  uint32_t u = tynel_check_u32_val(v);
  b->data[o] = (uint8_t)((u >> 24) & 0xFFu);
  b->data[o + 1] = (uint8_t)((u >> 16) & 0xFFu);
  b->data[o + 2] = (uint8_t)((u >> 8) & 0xFFu);
  b->data[o + 3] = (uint8_t)(u & 0xFFu);
}

static int32_t tynel_check_u16_offset(double off, int32_t len) {
  if (!isfinite(off) || trunc(off) != off || off < 0.0 || off + 2.0 > (double)len) {
    tynel_data_error();
  }
  return (int32_t)off;
}

static uint16_t tynel_check_u16_val(double v) {
  if (!isfinite(v) || trunc(v) != v || v < 0.0 || v > 65535.0) tynel_data_error();
  return (uint16_t)v;
}

static double tynel_bytes_bytes_read_u16_le(TynelBytes* b, double off) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u16_offset(off, b->length);
  uint16_t u = (uint16_t)((uint16_t)b->data[o] | ((uint16_t)b->data[o + 1] << 8));
  return (double)u;
}

static void tynel_bytes_bytes_write_u16_le(TynelBytes* b, double off, double v) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u16_offset(off, b->length);
  uint16_t u = tynel_check_u16_val(v);
  b->data[o] = (uint8_t)(u & 0xFFu);
  b->data[o + 1] = (uint8_t)((u >> 8) & 0xFFu);
}

static double tynel_bytes_bytes_read_f32_le(TynelBytes* b, double off) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u32_offset(off, b->length);
  uint32_t u = (uint32_t)b->data[o] | ((uint32_t)b->data[o + 1] << 8) | ((uint32_t)b->data[o + 2] << 16) | ((uint32_t)b->data[o + 3] << 24);
  float f = 0.0f;
  memcpy(&f, &u, sizeof(f));
  return (double)f;
}

static void tynel_bytes_bytes_write_f32_le(TynelBytes* b, double off, double v) {
  if (!b) tynel_data_error();
  int32_t o = tynel_check_u32_offset(off, b->length);
  float f = (float)v;
  uint32_t u = 0;
  memcpy(&u, &f, sizeof(u));
  b->data[o] = (uint8_t)(u & 0xFFu);
  b->data[o + 1] = (uint8_t)((u >> 8) & 0xFFu);
  b->data[o + 2] = (uint8_t)((u >> 16) & 0xFFu);
  b->data[o + 3] = (uint8_t)((u >> 24) & 0xFFu);
}

static void tynel_bytes_bytes_ensure_capacity(TynelBytes* b, double cap) {
  if (!b) tynel_data_error();
  if (!isfinite(cap) || trunc(cap) != cap || cap < 0.0 || cap > (double)TYNEL_MAX_BYTES) {
    tynel_data_error();
  }
  int32_t want = (int32_t)cap;
  if (b->capacity >= want) return;
  int32_t nc = b->capacity > 0 ? b->capacity * 2 : 16;
  if (nc < want) nc = want;
  if (nc > TYNEL_MAX_BYTES) nc = TYNEL_MAX_BYTES;
  uint8_t* nd = (uint8_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)nc);
  if (b->length > 0 && b->data) memcpy(nd, b->data, (size_t)b->length);
  b->data = nd;
  b->capacity = nc;
}

static void tynel_bytes_bytes_reset(TynelBytes* b) {
  if (!b) tynel_data_error();
  b->length = 0;
}

/* @tynel/crypto (FIPS 180-4 SHA-256) */
static uint32_t tynel_rotr32(uint32_t x, unsigned int n) {
  return (x >> n) | (x << (32u - n));
}

static void tynel_sha256_compute(const uint8_t* data, size_t len, uint8_t out[32]) {
  static const uint32_t k[64] = {
    0x428a2f98u,0x71374491u,0xb5c0fbcfu,0xe9b5dba5u,0x3956c25bu,0x59f111f1u,0x923f82a4u,0xab1c5ed5u,
    0xd807aa98u,0x12835b01u,0x243185beu,0x550c7dc3u,0x72be5d74u,0x80deb1feu,0x9bdc06a7u,0xc19bf174u,
    0xe49b69c1u,0xefbe4786u,0x0fc19dc6u,0x240ca1ccu,0x2de92c6fu,0x4a7484aau,0x5cb0a9dcu,0x76f988dau,
    0x983e5152u,0xa831c66du,0xb00327c8u,0xbf597fc7u,0xc6e00bf3u,0xd5a79147u,0x06ca6351u,0x14292967u,
    0x27b70a85u,0x2e1b2138u,0x4d2c6dfcu,0x53380d13u,0x650a7354u,0x766a0abbu,0x81c2c92eu,0x92722c85u,
    0xa2bfe8a1u,0xa81a664bu,0xc24b8b70u,0xc76c51a3u,0xd192e819u,0xd6990624u,0xf40e3585u,0x106aa070u,
    0x19a4c116u,0x1e376c08u,0x2748774cu,0x34b0bcb5u,0x391c0cb3u,0x4ed8aa4au,0x5b9cca4fu,0x682e6ff3u,
    0x748f82eeu,0x78a5636fu,0x84c87814u,0x8cc70208u,0x90befffau,0xa4506cebu,0xbef9a3f7u,0xc67178f2u
  };
  uint32_t h[8] = {
    0x6a09e667u,0xbb67ae85u,0x3c6ef372u,0xa54ff53au,
    0x510e527fu,0x9b05688cu,0x1f83d9abu,0x5be0cd19u
  };
  size_t rem = len % 64u;
  size_t pad_len = (rem < 56u) ? (56u - rem) : (120u - rem);
  size_t total = len + pad_len + 8u;
  uint8_t* msg = (uint8_t*)tynel_arena_alloc(&tynel_global_arena, total);
  if (len > 0 && data) memcpy(msg, data, len);
  msg[len] = 0x80u;
  uint64_t bit_len = (uint64_t)len * 8u;
  for (int i = 0; i < 8; i++) {
    msg[total - 1u - (size_t)i] = (uint8_t)((bit_len >> (i * 8)) & 0xFFu);
  }
  for (size_t off = 0; off < total; off += 64u) {
    uint32_t w[64];
    for (int i = 0; i < 16; i++) {
      const uint8_t* p = msg + off + (size_t)i * 4u;
      w[i] = ((uint32_t)p[0] << 24) | ((uint32_t)p[1] << 16) | ((uint32_t)p[2] << 8) | (uint32_t)p[3];
    }
    for (int i = 16; i < 64; i++) {
      uint32_t s0 = tynel_rotr32(w[i - 15], 7) ^ tynel_rotr32(w[i - 15], 18) ^ (w[i - 15] >> 3);
      uint32_t s1 = tynel_rotr32(w[i - 2], 17) ^ tynel_rotr32(w[i - 2], 19) ^ (w[i - 2] >> 10);
      w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }
    uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4], f = h[5], g = h[6], hh = h[7];
    for (int i = 0; i < 64; i++) {
      uint32_t S1 = tynel_rotr32(e, 6) ^ tynel_rotr32(e, 11) ^ tynel_rotr32(e, 25);
      uint32_t ch = (e & f) ^ ((~e) & g);
      uint32_t t1 = hh + S1 + ch + k[i] + w[i];
      uint32_t S0 = tynel_rotr32(a, 2) ^ tynel_rotr32(a, 13) ^ tynel_rotr32(a, 22);
      uint32_t maj = (a & b) ^ (a & c) ^ (b & c);
      uint32_t t2 = S0 + maj;
      hh = g; g = f; f = e; e = d + t1; d = c; c = b; b = a; a = t1 + t2;
    }
    h[0] += a; h[1] += b; h[2] += c; h[3] += d;
    h[4] += e; h[5] += f; h[6] += g; h[7] += hh;
  }
  for (int i = 0; i < 8; i++) {
    out[i * 4] = (uint8_t)((h[i] >> 24) & 0xFFu);
    out[i * 4 + 1] = (uint8_t)((h[i] >> 16) & 0xFFu);
    out[i * 4 + 2] = (uint8_t)((h[i] >> 8) & 0xFFu);
    out[i * 4 + 3] = (uint8_t)(h[i] & 0xFFu);
  }
}

static TynelBytes* tynel_crypto_sha256_bytes(TynelBytes* b) {
  if (!b) tynel_data_error();
  TynelBytes* out = tynel_bytes_alloc_len(32);
  tynel_sha256_compute(b->data, (size_t)b->length, out->data);
  return out;
}

static TynelString tynel_crypto_sha256_hex(TynelBytes* b) {
  return tynel_bytes_bytes_to_hex(tynel_crypto_sha256_bytes(b));
}

static TynelString tynel_crypto_sha256_string_hex(TynelString s) {
  return tynel_crypto_sha256_hex(tynel_bytes_bytes_from_utf8(s));
}

/* @tynel/path (POSIX lexical rules) */
static uint8_t tynel_path_is_absolute(TynelString p) {
  return (p.length > 0 && p.data[0] == (uint16_t)'/') ? 1 : 0;
}

static TynelString tynel_path_normalize(TynelString p) {
  if (p.length == 0) return tynel_ascii_to_string(".");
  int is_abs = p.data[0] == (uint16_t)'/';
  int trailing = p.length > 1 && p.data[p.length - 1] == (uint16_t)'/';
  int32_t max_segs = p.length + 1;
  int32_t* seg_start = (int32_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)max_segs * sizeof(int32_t));
  int32_t* seg_len = (int32_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)max_segs * sizeof(int32_t));
  int32_t nseg = 0;
  int32_t i = 0;
  while (i < p.length) {
    while (i < p.length && p.data[i] == (uint16_t)'/') i++;
    if (i >= p.length) break;
    int32_t s = i;
    while (i < p.length && p.data[i] != (uint16_t)'/') i++;
    int32_t l = i - s;
    if (l == 1 && p.data[s] == (uint16_t)'.') continue;
    if (l == 2 && p.data[s] == (uint16_t)'.' && p.data[s + 1] == (uint16_t)'.') {
      if (nseg > 0 && !(seg_len[nseg - 1] == 2 && p.data[seg_start[nseg - 1]] == (uint16_t)'.' && p.data[seg_start[nseg - 1] + 1] == (uint16_t)'.')) {
        nseg--;
      } else if (!is_abs) {
        seg_start[nseg] = s;
        seg_len[nseg] = l;
        nseg++;
      }
      continue;
    }
    seg_start[nseg] = s;
    seg_len[nseg] = l;
    nseg++;
  }
  if (nseg == 0) {
    return tynel_ascii_to_string(is_abs ? "/" : ".");
  }
  int32_t total = is_abs ? 1 : 0;
  for (int32_t k = 0; k < nseg; k++) {
    if (k > 0) total++;
    total += seg_len[k];
  }
  if (trailing) total++;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)total * sizeof(uint16_t));
  int32_t pos = 0;
  if (is_abs) buf[pos++] = (uint16_t)'/';
  for (int32_t k = 0; k < nseg; k++) {
    if (k > 0) buf[pos++] = (uint16_t)'/';
    memcpy(buf + pos, p.data + seg_start[k], (size_t)seg_len[k] * sizeof(uint16_t));
    pos += seg_len[k];
  }
  if (trailing) buf[pos++] = (uint16_t)'/';
  return (TynelString){ buf, pos };
}

static TynelString tynel_path_join(TynelString a, TynelString b) {
  if (a.length == 0 && b.length == 0) return tynel_ascii_to_string(".");
  if (a.length == 0) return tynel_path_normalize(b);
  if (b.length == 0) return tynel_path_normalize(a);
  return tynel_path_normalize(tynel_concat(tynel_concat(a, tynel_ascii_to_string("/")), b));
}

static TynelString tynel_path_join_all(TynelSlice parts) {
  if (parts.length <= 0) return tynel_ascii_to_string(".");
  TynelString* arr = (TynelString*)parts.data;
  TynelStringBuilder* sb = tynel_text_sb_new();
  int first = 1;
  for (int32_t i = 0; i < parts.length; i++) {
    if (arr[i].length == 0) continue;
    if (!first) tynel_text_sb_append_char(sb, (double)'/');
    tynel_text_sb_append(sb, arr[i]);
    first = 0;
  }
  if (first) return tynel_ascii_to_string(".");
  return tynel_path_normalize(tynel_text_sb_to_string(sb));
}

static TynelString tynel_path_dirname(TynelString p) {
  if (p.length == 0) return tynel_ascii_to_string(".");
  int32_t end = p.length;
  while (end > 1 && p.data[end - 1] == (uint16_t)'/') end--;
  int32_t i = end - 1;
  while (i >= 0 && p.data[i] != (uint16_t)'/') i--;
  if (i < 0) return tynel_ascii_to_string(".");
  if (i == 0) return tynel_ascii_to_string("/");
  while (i > 1 && p.data[i - 1] == (uint16_t)'/') i--;
  return tynel_text_sub_copy(p, 0, i);
}

static TynelString tynel_path_basename(TynelString p) {
  if (p.length == 0) return (TynelString){ NULL, 0 };
  int32_t end = p.length;
  while (end > 0 && p.data[end - 1] == (uint16_t)'/') end--;
  if (end == 0) return (TynelString){ NULL, 0 };
  int32_t start = end - 1;
  while (start >= 0 && p.data[start] != (uint16_t)'/') start--;
  return tynel_text_sub_copy(p, start + 1, end);
}

static TynelString tynel_path_basename_without_ext(TynelString p, TynelString ext) {
  TynelString base = tynel_path_basename(p);
  if (ext.length > 0 && ext.length <= base.length && tynel_text_ends_with(base, ext)) {
    return tynel_text_sub_copy(base, 0, base.length - ext.length);
  }
  return base;
}

static TynelString tynel_path_extname(TynelString p) {
  TynelString base = tynel_path_basename(p);
  for (int32_t i = base.length - 1; i > 0; i--) {
    if (base.data[i] == (uint16_t)'.') {
      return tynel_text_sub_copy(base, i, base.length);
    }
  }
  return (TynelString){ NULL, 0 };
}

static TynelString tynel_path_resolve_from(TynelString base, TynelString target) {
  if (tynel_path_is_absolute(target)) return tynel_path_normalize(target);
  return tynel_path_join(base, target);
}
