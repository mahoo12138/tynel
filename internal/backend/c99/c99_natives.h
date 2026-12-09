/* Tynel C99 Native ABI v1 runtime helpers (@tynel/math, @tynel/io, @tynel/test, @tynel/process, @tynel/text) */

static int tynel_argc = 0;
static char** tynel_argv = NULL;

static TynelString tynel_utf8_to_string(const char* s) {
  if (!s || !s[0]) return (TynelString){ NULL, 0 };
  size_t blen = strlen(s);
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (blen + 1u) * sizeof(uint16_t));
  int32_t out = 0;
  size_t i = 0;
  while (i < blen) {
    unsigned char c = (unsigned char)s[i];
    uint32_t cp = 0;
    if (c < 0x80u) {
      cp = c;
      i += 1u;
    } else if ((c & 0xE0u) == 0xC0u && i + 1u < blen) {
      cp = ((uint32_t)(c & 0x1Fu) << 6) | (uint32_t)((unsigned char)s[i + 1u] & 0x3Fu);
      i += 2u;
    } else if ((c & 0xF0u) == 0xE0u && i + 2u < blen) {
      cp = ((uint32_t)(c & 0x0Fu) << 12) | ((uint32_t)((unsigned char)s[i + 1u] & 0x3Fu) << 6) | (uint32_t)((unsigned char)s[i + 2u] & 0x3Fu);
      i += 3u;
    } else if ((c & 0xF8u) == 0xF0u && i + 3u < blen) {
      cp = ((uint32_t)(c & 0x07u) << 18) | ((uint32_t)((unsigned char)s[i + 1u] & 0x3Fu) << 12) | ((uint32_t)((unsigned char)s[i + 2u] & 0x3Fu) << 6) | (uint32_t)((unsigned char)s[i + 3u] & 0x3Fu);
      i += 4u;
    } else {
      cp = 0xFFFDu;
      i += 1u;
    }
    if (cp <= 0xFFFFu) {
      buf[out++] = (uint16_t)cp;
    } else {
      cp -= 0x10000u;
      buf[out++] = (uint16_t)(0xD800u + (cp >> 10));
      buf[out++] = (uint16_t)(0xDC00u + (cp & 0x3FFu));
    }
  }
  return (TynelString){ buf, out };
}

/* @tynel/math */
static double tynel_math_abs(double x) { return fabs(x); }
static double tynel_math_acos(double x) { return acos(x); }
static double tynel_math_asin(double x) { return asin(x); }
static double tynel_math_atan(double x) { return atan(x); }
static double tynel_math_atan2(double y, double x) { return atan2(y, x); }
static double tynel_math_ceil(double x) { return ceil(x); }
static double tynel_math_cos(double x) { return cos(x); }
static double tynel_math_exp(double x) { return exp(x); }
static double tynel_math_floor(double x) { return floor(x); }
static double tynel_math_hypot(double a, double b) { return hypot(a, b); }
static double tynel_math_log(double x) { return log(x); }
static double tynel_math_log10(double x) { return log10(x); }
static double tynel_math_log2(double x) { return log2(x); }
static double tynel_math_sin(double x) { return sin(x); }
static double tynel_math_sqrt(double x) { return sqrt(x); }
static double tynel_math_tan(double x) { return tan(x); }
static double tynel_math_trunc(double x) { return trunc(x); }

static double tynel_math_round(double x) {
  if (isnan(x) || isinf(x) || x == 0.0) return x;
  if (x >= -0.5 && x < 0.0) return copysign(0.0, -1.0);
  if (fabs(x) >= 4503599627370496.0) return x;
  double f = floor(x);
  if (x - f >= 0.5) return f + 1.0;
  return f;
}

static double tynel_math_sign(double x) {
  if (isnan(x) || x == 0.0) return x;
  return x < 0.0 ? -1.0 : 1.0;
}

static double tynel_math_min(double a, double b) {
  if (isnan(a) || isnan(b)) return NAN;
  if (a == 0.0 && b == 0.0) return (signbit(a) || signbit(b)) ? copysign(0.0, -1.0) : 0.0;
  return a < b ? a : b;
}

static double tynel_math_max(double a, double b) {
  if (isnan(a) || isnan(b)) return NAN;
  if (a == 0.0 && b == 0.0) return (!signbit(a) || !signbit(b)) ? 0.0 : copysign(0.0, -1.0);
  return a > b ? a : b;
}

static double tynel_math_pow(double base, double exponent) {
  if (isnan(exponent)) return NAN;
  if (exponent == 0.0) return 1.0;
  if (fabs(base) == 1.0 && isinf(exponent)) return NAN;
  return pow(base, exponent);
}

/* @tynel/io */
static void tynel_io_write_stdout(TynelString s) {
  tynel_fprint_utf16(stdout, s);
}

static void tynel_io_write_stdout_line(TynelString s) {
  tynel_fprint_utf16(stdout, s);
  fputc('\n', stdout);
}

static void tynel_io_write_stderr(TynelString s) {
  tynel_fprint_utf16(stderr, s);
}

static void tynel_io_write_stderr_line(TynelString s) {
  tynel_fprint_utf16(stderr, s);
  fputc('\n', stderr);
}

/* @tynel/test */
static void tynel_test_fail_cstr(const char* msg) {
  fprintf(stderr, "tynel: 断言失败：%s\n", msg);
  tynel_runtime_shutdown();
  exit(TYNEL_EXIT_TEST_ASSERT);
}

static void tynel_test_fail(TynelString msg) {
  fputs("tynel: 断言失败：", stderr);
  if (msg.length > 0) {
    tynel_fprint_utf16(stderr, msg);
  } else {
    fputs("调用了 fail()", stderr);
  }
  fputc('\n', stderr);
  tynel_runtime_shutdown();
  exit(TYNEL_EXIT_TEST_ASSERT);
}

static void tynel_test_assert(uint8_t cond, TynelString msg) {
  if (cond) return;
  fputs("tynel: 断言失败：", stderr);
  if (msg.length > 0) {
    tynel_fprint_utf16(stderr, msg);
  } else {
    fputs("条件为 false", stderr);
  }
  fputc('\n', stderr);
  tynel_runtime_shutdown();
  exit(TYNEL_EXIT_TEST_ASSERT);
}

static void tynel_test_assert_true(uint8_t actual) {
  if (!actual) tynel_test_fail_cstr("期望 true，实际为 false");
}

static void tynel_test_assert_false(uint8_t actual) {
  if (actual) tynel_test_fail_cstr("期望 false，实际为 true");
}

static void tynel_test_assert_equal_number(double actual, double expected) {
  if (actual != expected) tynel_test_fail_cstr("数值不相等");
}

static void tynel_test_assert_not_equal_number(double actual, double expected) {
  if (actual == expected) tynel_test_fail_cstr("数值不应相等");
}

static void tynel_test_assert_approx(double actual, double expected, double tolerance) {
  if (isnan(tolerance) || isinf(tolerance) || tolerance < 0.0) {
    tynel_test_fail_cstr("assertApprox 的 tolerance 非法");
  }
  if (isnan(actual) || isnan(expected)) {
    tynel_test_fail_cstr("assertApprox 包含 NaN");
  }
  if (isinf(actual) || isinf(expected)) {
    if (actual != expected) tynel_test_fail_cstr("近似比较失败");
    return;
  }
  if (fabs(actual - expected) > tolerance) {
    tynel_test_fail_cstr("近似比较超出误差上限");
  }
}

static void tynel_test_assert_equal_string(TynelString actual, TynelString expected) {
  if (!tynel_str_eq(actual, expected)) tynel_test_fail_cstr("字符串不相等");
}

static void tynel_test_assert_not_equal_string(TynelString actual, TynelString expected) {
  if (tynel_str_eq(actual, expected)) tynel_test_fail_cstr("字符串不应相等");
}

static void tynel_test_assert_equal_bool(uint8_t actual, uint8_t expected) {
  if ((actual ? 1 : 0) != (expected ? 1 : 0)) tynel_test_fail_cstr("布尔值不相等");
}

/* @tynel/process */
static double tynel_process_arg_count(void) {
  return (double)(tynel_argc > 1 ? tynel_argc - 1 : 0);
}

static TynelString tynel_process_arg_at(double index) {
  int count = tynel_argc > 1 ? tynel_argc - 1 : 0;
  int32_t idx = tynel_check_index(index, (int32_t)count);
  return tynel_utf8_to_string(tynel_argv[1 + idx]);
}

static TynelSlice tynel_process_args(void) {
  int32_t count = tynel_argc > 1 ? (int32_t)(tynel_argc - 1) : 0;
  TynelSlice out = { NULL, count, count };
  if (count > 0) {
    out.data = tynel_arena_alloc(&tynel_global_arena, (size_t)count * sizeof(TynelString));
    for (int32_t i = 0; i < count; i++) {
      ((TynelString*)out.data)[i] = tynel_utf8_to_string(tynel_argv[1 + i]);
    }
  }
  return out;
}

static void tynel_process_exit(double code) {
  if (!isfinite(code) || trunc(code) != code || code < 0.0 || code > 255.0) {
    tynel_data_error();
  }
  tynel_runtime_shutdown();
  exit((int)code);
}

/* @tynel/text */
static TynelString tynel_text_format_bool(uint8_t v) {
  return tynel_ascii_to_string(v ? "true" : "false");
}

static int32_t tynel_to_int_clamped(double v, int32_t lo, int32_t hi) {
  if (isnan(v) || v == 0.0) {
    if (0 < lo) return lo;
    if (0 > hi) return hi;
    return 0;
  }
  if (v <= (double)lo) return lo;
  if (v >= (double)hi) return hi;
  return (int32_t)trunc(v);
}

static TynelString tynel_text_sub_copy(TynelString s, int32_t start, int32_t end) {
  if (end <= start) return (TynelString){ NULL, 0 };
  int32_t n = end - start;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)n * sizeof(uint16_t));
  memcpy(buf, s.data + start, (size_t)n * sizeof(uint16_t));
  return (TynelString){ buf, n };
}

static TynelString tynel_text_char_at(TynelString s, double index) {
  if (isnan(index)) index = 0.0;
  if (isinf(index)) return (TynelString){ NULL, 0 };
  double t = trunc(index);
  if (t < 0.0 || t >= (double)s.length) return (TynelString){ NULL, 0 };
  return tynel_text_sub_copy(s, (int32_t)t, (int32_t)t + 1);
}

static double tynel_text_char_code_at(TynelString s, double index) {
  if (isnan(index)) index = 0.0;
  if (isinf(index)) return NAN;
  double t = trunc(index);
  if (t < 0.0 || t >= (double)s.length) return NAN;
  return (double)s.data[(int32_t)t];
}

static TynelString tynel_text_from_char_code(double code) {
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, sizeof(uint16_t));
  buf[0] = (uint16_t)(tynel_to_u32(code) & 0xFFFFu);
  return (TynelString){ buf, 1 };
}

static double tynel_text_index_of_from(TynelString s, TynelString needle, double from) {
  int32_t start = tynel_to_int_clamped(from, 0, s.length);
  if (needle.length == 0) return (double)start;
  if (needle.length > s.length - start) return -1.0;
  for (int32_t i = start; i <= s.length - needle.length; i++) {
    if (memcmp(s.data + i, needle.data, (size_t)needle.length * sizeof(uint16_t)) == 0) {
      return (double)i;
    }
  }
  return -1.0;
}

static double tynel_text_index_of(TynelString s, TynelString needle) {
  return tynel_text_index_of_from(s, needle, 0.0);
}

static double tynel_text_last_index_of_from(TynelString s, TynelString needle, double from) {
  int32_t max_start = s.length - needle.length;
  if (max_start < 0) return -1.0;
  int32_t start = isnan(from) ? max_start : tynel_to_int_clamped(from, 0, max_start);
  if (needle.length == 0) return (double)start;
  for (int32_t i = start; i >= 0; i--) {
    if (memcmp(s.data + i, needle.data, (size_t)needle.length * sizeof(uint16_t)) == 0) {
      return (double)i;
    }
  }
  return -1.0;
}

static double tynel_text_last_index_of(TynelString s, TynelString needle) {
  return tynel_text_last_index_of_from(s, needle, (double)s.length);
}

static uint8_t tynel_text_includes_from(TynelString s, TynelString needle, double from) {
  return tynel_text_index_of_from(s, needle, from) >= 0.0 ? 1 : 0;
}

static uint8_t tynel_text_includes(TynelString s, TynelString needle) {
  return tynel_text_index_of_from(s, needle, 0.0) >= 0.0 ? 1 : 0;
}

static uint8_t tynel_text_starts_with_at(TynelString s, TynelString prefix, double pos) {
  int32_t start = tynel_to_int_clamped(pos, 0, s.length);
  if (prefix.length == 0) return 1;
  if (start + prefix.length > s.length) return 0;
  return memcmp(s.data + start, prefix.data, (size_t)prefix.length * sizeof(uint16_t)) == 0 ? 1 : 0;
}

static uint8_t tynel_text_starts_with(TynelString s, TynelString prefix) {
  return tynel_text_starts_with_at(s, prefix, 0.0);
}

static uint8_t tynel_text_ends_with_at(TynelString s, TynelString suffix, double end_pos) {
  int32_t end = tynel_to_int_clamped(end_pos, 0, s.length);
  if (suffix.length == 0) return 1;
  if (suffix.length > end) return 0;
  return memcmp(s.data + (end - suffix.length), suffix.data, (size_t)suffix.length * sizeof(uint16_t)) == 0 ? 1 : 0;
}

static uint8_t tynel_text_ends_with(TynelString s, TynelString suffix) {
  return tynel_text_ends_with_at(s, suffix, (double)s.length);
}

static int32_t tynel_slice_idx(double v, int32_t len) {
  if (isnan(v) || v == 0.0) return 0;
  if (isinf(v)) return signbit(v) ? 0 : len;
  double t = trunc(v);
  if (t < 0.0) {
    double r = (double)len + t;
    return r < 0.0 ? 0 : (int32_t)r;
  }
  return t > (double)len ? len : (int32_t)t;
}

static TynelString tynel_text_slice(TynelString s, double start, double end) {
  int32_t a = tynel_slice_idx(start, s.length);
  int32_t b = tynel_slice_idx(end, s.length);
  return tynel_text_sub_copy(s, a, b);
}

static TynelString tynel_text_slice_from(TynelString s, double start) {
  int32_t a = tynel_slice_idx(start, s.length);
  return tynel_text_sub_copy(s, a, s.length);
}

static TynelString tynel_text_substring(TynelString s, double start, double end) {
  int32_t a = tynel_to_int_clamped(start, 0, s.length);
  int32_t b = tynel_to_int_clamped(end, 0, s.length);
  if (a > b) { int32_t tmp = a; a = b; b = tmp; }
  return tynel_text_sub_copy(s, a, b);
}

static TynelString tynel_text_substring_from(TynelString s, double start) {
  int32_t a = tynel_to_int_clamped(start, 0, s.length);
  return tynel_text_sub_copy(s, a, s.length);
}

static TynelString tynel_text_repeat(TynelString s, double count) {
  if (isnan(count)) count = 0.0;
  if (isinf(count) || count < 0.0) tynel_data_error();
  double t = trunc(count);
  if (t == 0.0 || s.length == 0) return (TynelString){ NULL, 0 };
  if (t > 16777216.0 || (double)s.length * t > 33554432.0) tynel_data_error();
  int32_t n = (int32_t)t;
  int32_t total = s.length * n;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)total * sizeof(uint16_t));
  for (int32_t i = 0; i < n; i++) {
    memcpy(buf + i * s.length, s.data, (size_t)s.length * sizeof(uint16_t));
  }
  return (TynelString){ buf, total };
}

static int tynel_is_es_space(uint16_t u) {
  return u == 0x0009u || u == 0x000Au || u == 0x000Bu || u == 0x000Cu || u == 0x000Du ||
         u == 0x0020u || u == 0x00A0u || u == 0x1680u || (u >= 0x2000u && u <= 0x200Au) ||
         u == 0x2028u || u == 0x2029u || u == 0x202Fu || u == 0x205Fu || u == 0x3000u || u == 0xFEFFu;
}

static TynelString tynel_text_trim_start(TynelString s) {
  int32_t i = 0;
  while (i < s.length && tynel_is_es_space(s.data[i])) i++;
  return tynel_text_sub_copy(s, i, s.length);
}

static TynelString tynel_text_trim_end(TynelString s) {
  int32_t j = s.length;
  while (j > 0 && tynel_is_es_space(s.data[j - 1])) j--;
  return tynel_text_sub_copy(s, 0, j);
}

static TynelString tynel_text_trim(TynelString s) {
  int32_t i = 0;
  int32_t j = s.length;
  while (i < j && tynel_is_es_space(s.data[i])) i++;
  while (j > i && tynel_is_es_space(s.data[j - 1])) j--;
  return tynel_text_sub_copy(s, i, j);
}

static double tynel_text_utf8_byte_len(TynelString s) {
  size_t total = 0;
  for (int32_t i = 0; i < s.length; i++) {
    uint32_t cp = s.data[i];
    if (cp >= 0xD800u && cp <= 0xDBFFu && i + 1 < s.length) {
      uint32_t lo = s.data[i + 1];
      if (lo >= 0xDC00u && lo <= 0xDFFFu) {
        total += 4u;
        i++;
        continue;
      }
    }
    if (cp < 0x80u) total += 1u;
    else if (cp < 0x800u) total += 2u;
    else total += 3u;
  }
  return (double)total;
}

static TynelString tynel_text_join(TynelSlice parts, TynelString sep) {
  if (parts.length <= 0) return (TynelString){ NULL, 0 };
  TynelString* arr = (TynelString*)parts.data;
  int32_t total = 0;
  for (int32_t i = 0; i < parts.length; i++) {
    total += arr[i].length;
    if (i > 0) total += sep.length;
  }
  if (total == 0) return (TynelString){ NULL, 0 };
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)total * sizeof(uint16_t));
  int32_t pos = 0;
  for (int32_t i = 0; i < parts.length; i++) {
    if (i > 0 && sep.length > 0) {
      memcpy(buf + pos, sep.data, (size_t)sep.length * sizeof(uint16_t));
      pos += sep.length;
    }
    if (arr[i].length > 0) {
      memcpy(buf + pos, arr[i].data, (size_t)arr[i].length * sizeof(uint16_t));
      pos += arr[i].length;
    }
  }
  return (TynelString){ buf, total };
}
