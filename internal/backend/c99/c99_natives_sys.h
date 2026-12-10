#ifndef TYNEL_C99_NATIVES_SYS_H
#define TYNEL_C99_NATIVES_SYS_H

#ifndef _WIN32
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <poll.h>
#include <signal.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>
extern char** environ;
#else
#include <direct.h>
#include <errno.h>
#endif

#define TYNEL_MAX_IO_BYTES (64u * 1024u * 1024u)
#define TYNEL_JSON_MAX_DEPTH 1024

/* ------------------------------------------------------------------ */
/* UTF-8 <-> TynelString (lossy decode matching Go []byte -> string)   */
/* ------------------------------------------------------------------ */

static TynelString tynel_utf8_to_string_lossy(const uint8_t* src, size_t len) {
  if (!src || len == 0) return (TynelString){ NULL, 0 };
  uint16_t* tmp = (uint16_t*)malloc(len * 2u * sizeof(uint16_t));
  if (!tmp) tynel_data_error();
  int32_t out_len = 0;
  size_t i = 0;
  while (i < len) {
    uint32_t cp = 0xFFFDu;
    uint8_t b0 = src[i];
    if (b0 < 0x80u) {
      cp = b0;
      i += 1;
    } else if ((b0 & 0xE0u) == 0xC0u && i + 1 < len) {
      uint8_t b1 = src[i + 1];
      if ((b1 & 0xC0u) == 0x80u) {
        uint32_t v = ((uint32_t)(b0 & 0x1Fu) << 6) | (uint32_t)(b1 & 0x3Fu);
        if (v >= 0x80u) {
          cp = v;
          i += 2;
        } else {
          i += 1;
        }
      } else {
        i += 1;
      }
    } else if ((b0 & 0xF0u) == 0xE0u && i + 2 < len) {
      uint8_t b1 = src[i + 1];
      uint8_t b2 = src[i + 2];
      if ((b1 & 0xC0u) == 0x80u && (b2 & 0xC0u) == 0x80u) {
        uint32_t v = ((uint32_t)(b0 & 0x0Fu) << 12) | ((uint32_t)(b1 & 0x3Fu) << 6) | (uint32_t)(b2 & 0x3Fu);
        if (v >= 0x800u && !(v >= 0xD800u && v <= 0xDFFFu)) {
          cp = v;
          i += 3;
        } else {
          i += 1;
        }
      } else {
        i += 1;
      }
    } else if ((b0 & 0xF8u) == 0xF0u && i + 3 < len) {
      uint8_t b1 = src[i + 1];
      uint8_t b2 = src[i + 2];
      uint8_t b3 = src[i + 3];
      if ((b1 & 0xC0u) == 0x80u && (b2 & 0xC0u) == 0x80u && (b3 & 0xC0u) == 0x80u) {
        uint32_t v = ((uint32_t)(b0 & 0x07u) << 18) | ((uint32_t)(b1 & 0x3Fu) << 12) |
                     ((uint32_t)(b2 & 0x3Fu) << 6) | (uint32_t)(b3 & 0x3Fu);
        if (v >= 0x10000u && v <= 0x10FFFFu) {
          cp = v;
          i += 4;
        } else {
          i += 1;
        }
      } else {
        i += 1;
      }
    } else {
      i += 1;
    }
    if (cp <= 0xFFFFu) {
      tmp[out_len++] = (uint16_t)cp;
    } else {
      uint32_t adj = cp - 0x10000u;
      tmp[out_len++] = (uint16_t)(0xD800u + (adj >> 10));
      tmp[out_len++] = (uint16_t)(0xDC00u + (adj & 0x3FFu));
    }
  }
  uint16_t* dst = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)out_len * sizeof(uint16_t));
  if (out_len > 0) memcpy(dst, tmp, (size_t)out_len * sizeof(uint16_t));
  free(tmp);
  return (TynelString){ dst, out_len };
}

static TynelString tynel_copy_u16_slice(const uint16_t* src, int32_t start, int32_t end) {
  if (end <= start) return (TynelString){ NULL, 0 };
  int32_t n = end - start;
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)n * sizeof(uint16_t));
  memcpy(buf, src + start, (size_t)n * sizeof(uint16_t));
  return (TynelString){ buf, n };
}

static int tynel_cmp_tynel_string_lex(TynelString a, TynelString b) {
  int32_t n = a.length < b.length ? a.length : b.length;
  for (int32_t i = 0; i < n; i++) {
    if (a.data[i] < b.data[i]) return -1;
    if (a.data[i] > b.data[i]) return 1;
  }
  if (a.length < b.length) return -1;
  if (a.length > b.length) return 1;
  return 0;
}

static int tynel_qsort_str_cmp(const void* pa, const void* pb) {
  const TynelString* a = (const TynelString*)pa;
  const TynelString* b = (const TynelString*)pb;
  return tynel_cmp_tynel_string_lex(*a, *b);
}

/* ------------------------------------------------------------------ */
/* @tynel/path: parse / format                                        */
/* ------------------------------------------------------------------ */

static void tynel_path_parse_raw(
    TynelString p,
    TynelString* out_root,
    TynelString* out_dir,
    TynelString* out_base,
    TynelString* out_ext,
    TynelString* out_name) {
  *out_root = (TynelString){ NULL, 0 };
  *out_dir = (TynelString){ NULL, 0 };
  *out_base = (TynelString){ NULL, 0 };
  *out_ext = (TynelString){ NULL, 0 };
  *out_name = (TynelString){ NULL, 0 };
  if (p.length == 0) return;

  int is_abs = (p.data[0] == '/');
  int32_t start_part = 0;
  if (is_abs) {
    *out_root = tynel_ascii_to_string("/");
    start_part = 1;
  }
  int32_t end = -1;
  int32_t start_dot = -1;
  int32_t start_slash = 0;
  int pre_dot_state = 0;
  int matched_slash = 1;
  for (int32_t i = p.length - 1; i >= start_part; i--) {
    uint16_t c = p.data[i];
    if (c == '/') {
      if (!matched_slash) {
        start_slash = i + 1;
        break;
      }
      continue;
    }
    if (end == -1) {
      matched_slash = 0;
      end = i + 1;
    }
    if (c == '.') {
      if (start_dot == -1) {
        start_dot = i;
      } else if (pre_dot_state != 1) {
        pre_dot_state = 1;
      }
    } else if (start_dot != -1) {
      pre_dot_state = -1;
    }
  }
  if (end != -1) {
    int32_t base_start = start_slash;
    if (base_start < start_part) base_start = start_part;
    int has_valid_ext = (start_dot != -1 && pre_dot_state != 0 &&
                         !(pre_dot_state == 1 && start_dot == end - 1 && start_dot == base_start + 1));
    if (has_valid_ext) {
      *out_name = tynel_copy_u16_slice(p.data, base_start, start_dot);
      *out_ext = tynel_copy_u16_slice(p.data, start_dot, end);
    } else {
      *out_name = tynel_copy_u16_slice(p.data, base_start, end);
    }
    *out_base = tynel_copy_u16_slice(p.data, base_start, end);
  }
  if (is_abs && start_slash <= 1) {
    *out_dir = tynel_ascii_to_string("/");
  } else if (start_slash > start_part) {
    *out_dir = tynel_copy_u16_slice(p.data, 0, start_slash - 1);
  }
}

static TynelString tynel_path_format_raw(
    TynelString root,
    TynelString dir,
    TynelString base,
    TynelString ext,
    TynelString name) {
  TynelString d = dir.length > 0 ? dir : root;
  TynelString b = base;
  if (b.length == 0) {
    if (ext.length > 0) {
      TynelString sep = (ext.data[0] != '.') ? tynel_ascii_to_string(".") : (TynelString){ NULL, 0 };
      b = tynel_concat(name, tynel_concat(sep, ext));
    } else {
      b = name;
    }
  }
  if (d.length == 0) {
    return b;
  }
  if (tynel_str_eq(d, root)) {
    return tynel_concat(d, b);
  }
  return tynel_concat(d, tynel_concat(tynel_ascii_to_string("/"), b));
}

/* ------------------------------------------------------------------ */
/* @tynel/encoding: query_parse / query_stringify                     */
/* ------------------------------------------------------------------ */

static uint8_t tynel_encoding_query_parse_raw(
    TynelString raw,
    TynelSlice* out_keys,
    TynelSlice* out_vals,
    TynelString* out_err) {
  *out_keys = (TynelSlice){ NULL, 0, 0 };
  *out_vals = (TynelSlice){ NULL, 0, 0 };
  *out_err = (TynelString){ NULL, 0 };

  TynelString s = raw;
  if (s.length > 0 && s.data[0] == '?') {
    s.data += 1;
    s.length -= 1;
  }
  if (s.length == 0) return 1;

  int32_t cap = 4;
  TynelString* keys = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  TynelString* vals = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  if (!keys || !vals) tynel_data_error();
  int32_t count = 0;

  int32_t start = 0;
  for (int32_t i = 0; i <= s.length; i++) {
    if (i == s.length || s.data[i] == '&') {
      int32_t plen = i - start;
      if (plen > 0) {
        int32_t eq = -1;
        for (int32_t j = start; j < i; j++) {
          if (s.data[j] == '=') {
            eq = j;
            break;
          }
        }
        TynelString rk = (eq >= 0) ? (TynelString){ s.data + start, eq - start }
                                   : (TynelString){ s.data + start, plen };
        TynelString rv = (eq >= 0) ? (TynelString){ s.data + eq + 1, i - (eq + 1) }
                                   : (TynelString){ NULL, 0 };
        TynelString dk = { NULL, 0 }, dv = { NULL, 0 }, derr = { NULL, 0 };
        if (!tynel_encoding_url_decode_query_raw(rk, &dk, &derr)) {
          *out_err = tynel_concat(tynel_ascii_to_string("invalid query key: "), derr);
          free(keys);
          free(vals);
          return 0;
        }
        if (!tynel_encoding_url_decode_query_raw(rv, &dv, &derr)) {
          *out_err = tynel_concat(tynel_ascii_to_string("invalid query value: "), derr);
          free(keys);
          free(vals);
          return 0;
        }
        if (count >= cap) {
          cap *= 2;
          keys = (TynelString*)realloc(keys, (size_t)cap * sizeof(TynelString));
          vals = (TynelString*)realloc(vals, (size_t)cap * sizeof(TynelString));
          if (!keys || !vals) tynel_data_error();
        }
        keys[count] = dk;
        vals[count] = dv;
        count++;
      }
      start = i + 1;
    }
  }
  if (count > 0) {
    TynelString* ak = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)count * sizeof(TynelString));
    TynelString* av = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)count * sizeof(TynelString));
    memcpy(ak, keys, (size_t)count * sizeof(TynelString));
    memcpy(av, vals, (size_t)count * sizeof(TynelString));
    out_keys->data = ak;
    out_keys->length = count;
    out_keys->capacity = count;
    out_vals->data = av;
    out_vals->length = count;
    out_vals->capacity = count;
  }
  free(keys);
  free(vals);
  return 1;
}

static TynelString tynel_encoding_query_stringify_raw(int32_t n, const TynelString* keys, const TynelString* vals) {
  if (n <= 0) return (TynelString){ NULL, 0 };
  TynelStringBuilder* sb = tynel_text_sb_with_capacity((double)(n * 16));
  TynelString amp = tynel_ascii_to_string("&");
  TynelString eq = tynel_ascii_to_string("=");
  for (int32_t i = 0; i < n; i++) {
    if (i > 0) tynel_text_sb_append(sb, amp);
    tynel_text_sb_append(sb, tynel_encoding_url_encode_query(keys[i]));
    tynel_text_sb_append(sb, eq);
    tynel_text_sb_append(sb, tynel_encoding_url_encode_query(vals[i]));
  }
  return tynel_text_sb_to_string(sb);
}

/* ------------------------------------------------------------------ */
/* @tynel/io: read_stdin_all / read_stdin_line / read_stdin_bytes     */
/* ------------------------------------------------------------------ */

static int tynel_io_read_all_fd_bytes(uint8_t** out_buf, size_t* out_len, int* out_too_large, TynelString* out_err) {
  *out_buf = NULL;
  *out_len = 0;
  *out_too_large = 0;
  *out_err = (TynelString){ NULL, 0 };

  size_t cap = 4096;
  size_t len = 0;
  uint8_t* buf = (uint8_t*)malloc(cap);
  if (!buf) tynel_data_error();

  for (;;) {
    if (len == cap) {
      size_t next_cap = cap * 2u;
      if (next_cap > TYNEL_MAX_IO_BYTES + 1u) next_cap = TYNEL_MAX_IO_BYTES + 1u;
      if (next_cap == cap) break;
      uint8_t* nb = (uint8_t*)realloc(buf, next_cap);
      if (!nb) tynel_data_error();
      buf = nb;
      cap = next_cap;
    }
    size_t want = cap - len;
    if (len + want > TYNEL_MAX_IO_BYTES + 1u) {
      want = (TYNEL_MAX_IO_BYTES + 1u) - len;
    }
    size_t n = fread(buf + len, 1, want, stdin);
    len += n;
    if (len > TYNEL_MAX_IO_BYTES) {
      free(buf);
      *out_too_large = 1;
      return 0;
    }
    if (n < want) {
      if (ferror(stdin)) {
        *out_err = tynel_ascii_to_string(strerror(errno));
        free(buf);
        return 0;
      }
      break;
    }
  }
  *out_buf = buf;
  *out_len = len;
  return 1;
}

static uint8_t tynel_io_read_stdin_all_raw(TynelString* out_val, uint8_t* out_eof, TynelString* out_err) {
  uint8_t* buf = NULL;
  size_t len = 0;
  int too_large = 0;
  *out_val = (TynelString){ NULL, 0 };
  *out_eof = 0;
  *out_err = (TynelString){ NULL, 0 };
  if (!tynel_io_read_all_fd_bytes(&buf, &len, &too_large, out_err)) {
    if (too_large) {
      *out_err = tynel_utf8_to_string_lossy((const uint8_t*)"stdin exceeds 64 MiB limit", 26);
    }
    return 0;
  }
  *out_val = tynel_utf8_to_string_lossy(buf, len);
  free(buf);
  *out_eof = 1;
  return 1;
}

static uint8_t tynel_io_read_stdin_bytes_raw(TynelBytes** out_val, uint8_t* out_eof, TynelString* out_err) {
  uint8_t* buf = NULL;
  size_t len = 0;
  int too_large = 0;
  *out_val = tynel_bytes_bytes_new(0.0);
  *out_eof = 0;
  *out_err = (TynelString){ NULL, 0 };
  if (!tynel_io_read_all_fd_bytes(&buf, &len, &too_large, out_err)) {
    if (too_large) {
      *out_err = tynel_ascii_to_string("stdin exceeds 64 MiB limit");
    }
    return 0;
  }
  TynelBytes* b = tynel_bytes_bytes_new((double)len);
  if (len > 0 && b->data) {
    memcpy(b->data, buf, len);
  }
  free(buf);
  *out_val = b;
  *out_eof = 1;
  return 1;
}

static uint8_t tynel_io_read_stdin_line_raw(TynelString* out_val, uint8_t* out_eof, TynelString* out_err) {
  *out_val = (TynelString){ NULL, 0 };
  *out_eof = 0;
  *out_err = (TynelString){ NULL, 0 };

  size_t cap = 256;
  size_t len = 0;
  uint8_t* buf = (uint8_t*)malloc(cap);
  if (!buf) tynel_data_error();

  for (;;) {
    int c = fgetc(stdin);
    if (c == EOF) {
      if (ferror(stdin)) {
        *out_err = tynel_ascii_to_string(strerror(errno));
        free(buf);
        return 0;
      }
      if (len == 0) {
        free(buf);
        *out_eof = 1;
        return 1;
      }
      break;
    }
    if (c == '\n') break;
    if (len >= cap) {
      cap *= 2u;
      uint8_t* nb = (uint8_t*)realloc(buf, cap);
      if (!nb) tynel_data_error();
      buf = nb;
    }
    buf[len++] = (uint8_t)c;
  }
  if (len > 0 && buf[len - 1] == '\r') {
    len--;
  }
  *out_val = tynel_utf8_to_string_lossy(buf, len);
  free(buf);
  return 1;
}

/* ------------------------------------------------------------------ */
/* @tynel/fs: 18 synchronous POSIX bindings                         */
/* ------------------------------------------------------------------ */

static const char* tynel_fs_errno_code(int e) {
  switch (e) {
    case ENOENT: return "ENOENT";
    case EEXIST: return "EEXIST";
    case EISDIR: return "EISDIR";
    case ENOTDIR: return "ENOTDIR";
    case EACCES: return "EACCES";
    case EPERM: return "EPERM";
    case EINVAL: return "EINVAL";
    case EBADF: return "EBADF";
    case ENAMETOOLONG: return "ENAMETOOLONG";
    case ENOSPC: return "ENOSPC";
    case EROFS: return "EROFS";
    case EXDEV: return "EXDEV";
    case EFBIG: return "EFBIG";
    case ENOTEMPTY: return "ENOTEMPTY";
#ifdef ELOOP
    case ELOOP: return "ELOOP";
#endif
    default: return "EIO";
  }
}

static int tynel_fs_check_path(TynelString p, char** out_cstr, TynelString* out_code, TynelString* out_err) {
  *out_cstr = NULL;
  if (p.length == 0) {
    *out_code = tynel_ascii_to_string("EINVAL");
    *out_err = tynel_ascii_to_string("path cannot be empty");
    return 0;
  }
  for (int32_t i = 0; i < p.length; i++) {
    if (p.data[i] == 0) {
      *out_code = tynel_ascii_to_string("EINVAL");
      *out_err = tynel_ascii_to_string("path contains NUL byte");
      return 0;
    }
  }
  size_t blen = 0;
  uint8_t* u8 = tynel_string_to_utf8_cstr(p, &blen);
  *out_cstr = (char*)u8;
  return 1;
}

static int tynel_fs_check_no_nul(TynelString p, char** out_cstr, TynelString* out_code, TynelString* out_err) {
  *out_cstr = NULL;
  for (int32_t i = 0; i < p.length; i++) {
    if (p.data[i] == 0) {
      *out_code = tynel_ascii_to_string("EINVAL");
      *out_err = tynel_ascii_to_string("argument contains NUL byte");
      return 0;
    }
  }
  size_t blen = 0;
  uint8_t* u8 = tynel_string_to_utf8_cstr(p, &blen);
  *out_cstr = (char*)u8;
  return 1;
}

static void tynel_fs_set_errno(int e, TynelString* out_code, TynelString* out_err) {
  *out_code = tynel_ascii_to_string(tynel_fs_errno_code(e));
  *out_err = tynel_ascii_to_string(strerror(e));
}

#ifdef _WIN32
#include <wchar.h>

static wchar_t* tynel_win_utf8_to_wide(const char* u8) {
  if (!u8) return NULL;
  int wlen = MultiByteToWideChar(CP_UTF8, 0, u8, -1, NULL, 0);
  if (wlen <= 0) {
    wchar_t* empty = (wchar_t*)calloc(1, sizeof(wchar_t));
    if (!empty) tynel_data_error();
    return empty;
  }
  wchar_t* ws = (wchar_t*)malloc((size_t)wlen * sizeof(wchar_t));
  if (!ws) tynel_data_error();
  MultiByteToWideChar(CP_UTF8, 0, u8, -1, ws, wlen);
  return ws;
}

static TynelString tynel_win_wide_to_string(const wchar_t* ws, int32_t wlen) {
  if (!ws || wlen <= 0) return (TynelString){ NULL, 0 };
  uint16_t* dst = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)wlen * sizeof(uint16_t));
  for (int32_t i = 0; i < wlen; i++) dst[i] = (uint16_t)ws[i];
  return (TynelString){ dst, wlen };
}

static const char* tynel_win_err_code(DWORD e) {
  switch (e) {
    case ERROR_FILE_NOT_FOUND:
    case ERROR_PATH_NOT_FOUND:
    case ERROR_INVALID_DRIVE:
    case ERROR_BAD_NETPATH:
      return "ENOENT";
    case ERROR_ALREADY_EXISTS:
    case ERROR_FILE_EXISTS:
      return "EEXIST";
    case ERROR_DIRECTORY:
      return "ENOTDIR";
    case ERROR_ACCESS_DENIED:
    case ERROR_SHARING_VIOLATION:
    case ERROR_LOCK_VIOLATION:
      return "EACCES";
    case ERROR_DIR_NOT_EMPTY:
      return "ENOTEMPTY";
    case ERROR_FILENAME_EXCED_RANGE:
      return "ENAMETOOLONG";
    case ERROR_DISK_FULL:
    case ERROR_HANDLE_DISK_FULL:
      return "ENOSPC";
    case ERROR_WRITE_PROTECT:
      return "EROFS";
    case ERROR_NOT_SAME_DEVICE:
      return "EXDEV";
    case ERROR_INVALID_PARAMETER:
    case ERROR_INVALID_NAME:
    case ERROR_BAD_PATHNAME:
      return "EINVAL";
    case ERROR_INVALID_HANDLE:
      return "EBADF";
    default:
      return "EIO";
  }
}

static void tynel_win_set_err(DWORD e, TynelString* out_code, TynelString* out_err) {
  *out_code = tynel_ascii_to_string(tynel_win_err_code(e));
  char buf[256];
  DWORD n = FormatMessageA(
      FORMAT_MESSAGE_FROM_SYSTEM | FORMAT_MESSAGE_IGNORE_INSERTS,
      NULL,
      e,
      MAKELANGID(LANG_NEUTRAL, SUBLANG_DEFAULT),
      buf,
      (DWORD)sizeof(buf),
      NULL);
  if (n == 0) {
    snprintf(buf, sizeof(buf), "win32 error %lu", (unsigned long)e);
  } else {
    while (n > 0 && (buf[n - 1] == '\r' || buf[n - 1] == '\n' || buf[n - 1] == ' ')) {
      buf[--n] = '\0';
    }
  }
  *out_err = tynel_ascii_to_string(buf);
}

static int tynel_fs_remove_all_w(const wchar_t* wpath, TynelString* out_code, TynelString* out_err) {
  DWORD attrs = GetFileAttributesW(wpath);
  if (attrs == INVALID_FILE_ATTRIBUTES) {
    DWORD e = GetLastError();
    if (e == ERROR_FILE_NOT_FOUND || e == ERROR_PATH_NOT_FOUND) return 1;
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  if (!(attrs & FILE_ATTRIBUTE_DIRECTORY)) {
    if (attrs & FILE_ATTRIBUTE_READONLY) {
      SetFileAttributesW(wpath, attrs & ~FILE_ATTRIBUTE_READONLY);
    }
    if (!DeleteFileW(wpath)) {
      DWORD e = GetLastError();
      if (e != ERROR_FILE_NOT_FOUND && e != ERROR_PATH_NOT_FOUND) {
        tynel_win_set_err(e, out_code, out_err);
        return 0;
      }
    }
    return 1;
  }
  if (!(attrs & FILE_ATTRIBUTE_REPARSE_POINT)) {
    size_t plen = wcslen(wpath);
    wchar_t* pattern = (wchar_t*)malloc((plen + 3u) * sizeof(wchar_t));
    if (!pattern) tynel_data_error();
    memcpy(pattern, wpath, plen * sizeof(wchar_t));
    size_t pos = plen;
    if (pos > 0 && pattern[pos - 1] != L'\\' && pattern[pos - 1] != L'/') {
      pattern[pos++] = L'\\';
    }
    pattern[pos++] = L'*';
    pattern[pos] = L'\0';
    WIN32_FIND_DATAW ffd;
    HANDLE hf = FindFirstFileW(pattern, &ffd);
    free(pattern);
    if (hf != INVALID_HANDLE_VALUE) {
      do {
        if ((ffd.cFileName[0] == L'.' && ffd.cFileName[1] == L'\0') ||
            (ffd.cFileName[0] == L'.' && ffd.cFileName[1] == L'.' && ffd.cFileName[2] == L'\0')) {
          continue;
        }
        size_t clen = wcslen(ffd.cFileName);
        wchar_t* child = (wchar_t*)malloc((plen + 2u + clen) * sizeof(wchar_t));
        if (!child) tynel_data_error();
        memcpy(child, wpath, plen * sizeof(wchar_t));
        size_t cpos = plen;
        if (cpos > 0 && child[cpos - 1] != L'\\' && child[cpos - 1] != L'/') {
          child[cpos++] = L'\\';
        }
        memcpy(child + cpos, ffd.cFileName, (clen + 1u) * sizeof(wchar_t));
        int ok = tynel_fs_remove_all_w(child, out_code, out_err);
        free(child);
        if (!ok) {
          FindClose(hf);
          return 0;
        }
      } while (FindNextFileW(hf, &ffd));
      FindClose(hf);
    }
  }
  if (!RemoveDirectoryW(wpath)) {
    DWORD e = GetLastError();
    if (e != ERROR_FILE_NOT_FOUND && e != ERROR_PATH_NOT_FOUND) {
      tynel_win_set_err(e, out_code, out_err);
      return 0;
    }
  }
  return 1;
}

typedef struct TynelWinPipeReader {
  HANDLE hpipe;
  uint8_t* buf;
  size_t len;
  size_t cap;
} TynelWinPipeReader;

static unsigned __stdcall tynel_win_pipe_reader_fn(void* raw) {
  TynelWinPipeReader* r = (TynelWinPipeReader*)raw;
  r->cap = 1024u;
  r->len = 0u;
  r->buf = (uint8_t*)malloc(r->cap);
  if (!r->buf) tynel_data_error();
  for (;;) {
    if (r->cap - r->len < 512u) {
      r->cap *= 2u;
      r->buf = (uint8_t*)realloc(r->buf, r->cap);
      if (!r->buf) tynel_data_error();
    }
    DWORD nr = 0;
    if (!ReadFile(r->hpipe, r->buf + r->len, (DWORD)(r->cap - r->len), &nr, NULL) || nr == 0) {
      break;
    }
    r->len += (size_t)nr;
  }
  return 0u;
}

static void tynel_win_append_quoted_arg(wchar_t** buf, size_t* len, size_t* cap, const wchar_t* arg) {
  int need_quote = (*arg == L'\0');
  for (const wchar_t* p = arg; *p; p++) {
    if (*p == L' ' || *p == L'\t' || *p == L'"') { need_quote = 1; break; }
  }
  #define WIN_CMD_PUSH(ch) do { \
    if (*len + 2u >= *cap) { \
      *cap = (*cap > 0) ? (*cap * 2u) : 256u; \
      *buf = (wchar_t*)realloc(*buf, (*cap) * sizeof(wchar_t)); \
      if (!*buf) tynel_data_error(); \
    } \
    (*buf)[(*len)++] = (ch); \
    (*buf)[*len] = L'\0'; \
  } while (0)

  if (!need_quote) {
    for (const wchar_t* p = arg; *p; p++) WIN_CMD_PUSH(*p);
    return;
  }
  WIN_CMD_PUSH(L'"');
  for (const wchar_t* p = arg; *p; p++) {
    size_t bs = 0;
    while (*p == L'\\') { bs++; p++; }
    if (*p == L'\0') {
      for (size_t k = 0; k < bs * 2u; k++) WIN_CMD_PUSH(L'\\');
      break;
    } else if (*p == L'"') {
      for (size_t k = 0; k < bs * 2u + 1u; k++) WIN_CMD_PUSH(L'\\');
      WIN_CMD_PUSH(L'"');
    } else {
      for (size_t k = 0; k < bs; k++) WIN_CMD_PUSH(L'\\');
      WIN_CMD_PUSH(*p);
    }
  }
  WIN_CMD_PUSH(L'"');
  #undef WIN_CMD_PUSH
}
#endif

static uint8_t tynel_fs_read_file_bytes_impl(
    TynelString p,
    uint8_t** out_buf,
    size_t* out_len,
    TynelString* out_code,
    TynelString* out_err) {
  *out_buf = NULL;
  *out_len = 0;
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };

  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;

#ifndef _WIN32
  int fd = open(path, O_RDONLY);
  if (fd < 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  struct stat st;
  if (fstat(fd, &st) != 0) {
    int e = errno;
    close(fd);
    tynel_fs_set_errno(e, out_code, out_err);
    return 0;
  }
  if (S_ISDIR(st.st_mode)) {
    close(fd);
    *out_code = tynel_ascii_to_string("EISDIR");
    *out_err = tynel_ascii_to_string("is a directory");
    return 0;
  }
  if (st.st_size > (off_t)TYNEL_MAX_IO_BYTES) {
    close(fd);
    *out_code = tynel_ascii_to_string("EFBIG");
    *out_err = tynel_ascii_to_string("file exceeds 64 MiB limit");
    return 0;
  }
  size_t cap = st.st_size > 0 ? (size_t)st.st_size : 256u;
  uint8_t* buf = (uint8_t*)malloc(cap + 1u);
  if (!buf) tynel_data_error();
  size_t len = 0;
  for (;;) {
    if (len == cap) {
      size_t nc = cap * 2u;
      if (nc > TYNEL_MAX_IO_BYTES + 1u) nc = TYNEL_MAX_IO_BYTES + 1u;
      if (nc == cap) break;
      uint8_t* nb = (uint8_t*)realloc(buf, nc + 1u);
      if (!nb) tynel_data_error();
      buf = nb;
      cap = nc;
    }
    size_t want = (TYNEL_MAX_IO_BYTES + 1u) - len;
    if (want > cap - len) want = cap - len;
    ssize_t n = read(fd, buf + len, want);
    if (n < 0) {
      if (errno == EINTR) continue;
      int e = errno;
      close(fd);
      free(buf);
        tynel_fs_set_errno(e, out_code, out_err);
      return 0;
    }
    if (n == 0) break;
    len += (size_t)n;
    if (len > TYNEL_MAX_IO_BYTES) {
      close(fd);
      free(buf);
        *out_code = tynel_ascii_to_string("EFBIG");
      *out_err = tynel_ascii_to_string("file exceeds 64 MiB limit");
      return 0;
    }
  }
  close(fd);
  *out_buf = buf;
  *out_len = len;
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  DWORD attrs = GetFileAttributesW(wpath);
  if (attrs == INVALID_FILE_ATTRIBUTES) {
    DWORD e = GetLastError();
    free(wpath);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  if (attrs & FILE_ATTRIBUTE_DIRECTORY) {
    free(wpath);
    *out_code = tynel_ascii_to_string("EISDIR");
    *out_err = tynel_ascii_to_string("is a directory");
    return 0;
  }
  HANDLE h = CreateFileW(
      wpath, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
      NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
  free(wpath);
  if (h == INVALID_HANDLE_VALUE) {
    tynel_win_set_err(GetLastError(), out_code, out_err);
    return 0;
  }
  LARGE_INTEGER fsz;
  fsz.QuadPart = 0;
  if (GetFileSizeEx(h, &fsz) && fsz.QuadPart > (LONGLONG)TYNEL_MAX_IO_BYTES) {
    CloseHandle(h);
    *out_code = tynel_ascii_to_string("EFBIG");
    *out_err = tynel_ascii_to_string("file exceeds 64 MiB limit");
    return 0;
  }
  size_t cap = (fsz.QuadPart > 0) ? (size_t)fsz.QuadPart : 256u;
  uint8_t* buf = (uint8_t*)malloc(cap + 1u);
  if (!buf) tynel_data_error();
  size_t len = 0;
  for (;;) {
    if (len == cap) {
      size_t nc = cap * 2u;
      if (nc > TYNEL_MAX_IO_BYTES + 1u) nc = TYNEL_MAX_IO_BYTES + 1u;
      if (nc == cap) break;
      uint8_t* nb = (uint8_t*)realloc(buf, nc + 1u);
      if (!nb) tynel_data_error();
      buf = nb;
      cap = nc;
    }
    size_t want = (TYNEL_MAX_IO_BYTES + 1u) - len;
    if (want > cap - len) want = cap - len;
    DWORD nr = 0;
    if (!ReadFile(h, buf + len, (DWORD)want, &nr, NULL)) {
      DWORD e = GetLastError();
      CloseHandle(h);
      free(buf);
      tynel_win_set_err(e, out_code, out_err);
      return 0;
    }
    if (nr == 0) break;
    len += (size_t)nr;
    if (len > TYNEL_MAX_IO_BYTES) {
      CloseHandle(h);
      free(buf);
      *out_code = tynel_ascii_to_string("EFBIG");
      *out_err = tynel_ascii_to_string("file exceeds 64 MiB limit");
      return 0;
    }
  }
  CloseHandle(h);
  *out_buf = buf;
  *out_len = len;
  return 1;
#endif
}

static uint8_t tynel_fs_read_text_file_raw(
    TynelString p,
    TynelString* out_val,
    TynelString* out_code,
    TynelString* out_err) {
  *out_val = (TynelString){ NULL, 0 };
  uint8_t* buf = NULL;
  size_t len = 0;
  if (!tynel_fs_read_file_bytes_impl(p, &buf, &len, out_code, out_err)) return 0;
  *out_val = tynel_utf8_to_string_lossy(buf, len);
  free(buf);
  return 1;
}

static uint8_t tynel_fs_read_bytes_file_raw(
    TynelString p,
    TynelBytes** out_val,
    TynelString* out_code,
    TynelString* out_err) {
  *out_val = tynel_bytes_bytes_new(0.0);
  uint8_t* buf = NULL;
  size_t len = 0;
  if (!tynel_fs_read_file_bytes_impl(p, &buf, &len, out_code, out_err)) return 0;
  TynelBytes* b = tynel_bytes_bytes_new((double)len);
  if (len > 0 && b->data) memcpy(b->data, buf, len);
  free(buf);
  *out_val = b;
  return 1;
}

static uint8_t tynel_fs_write_bytes_impl(
    TynelString p,
    const uint8_t* data,
    size_t len,
    int append,
    TynelString* out_code,
    TynelString* out_err) {
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  int flags = O_CREAT | O_WRONLY | (append ? O_APPEND : O_TRUNC);
  int fd = open(path, flags, 0644);
  if (fd < 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  size_t off = 0;
  while (off < len) {
    ssize_t n = write(fd, data + off, len - off);
    if (n < 0) {
      if (errno == EINTR) continue;
      int e = errno;
      close(fd);
        tynel_fs_set_errno(e, out_code, out_err);
      return 0;
    }
    off += (size_t)n;
  }
  if (close(fd) != 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  DWORD attrs = GetFileAttributesW(wpath);
  if (attrs != INVALID_FILE_ATTRIBUTES && (attrs & FILE_ATTRIBUTE_DIRECTORY)) {
    free(wpath);
    *out_code = tynel_ascii_to_string("EISDIR");
    *out_err = tynel_ascii_to_string("is a directory");
    return 0;
  }
  HANDLE h = CreateFileW(
      wpath,
      append ? FILE_APPEND_DATA : GENERIC_WRITE,
      FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
      NULL,
      append ? OPEN_ALWAYS : CREATE_ALWAYS,
      FILE_ATTRIBUTE_NORMAL,
      NULL);
  free(wpath);
  if (h == INVALID_HANDLE_VALUE) {
    tynel_win_set_err(GetLastError(), out_code, out_err);
    return 0;
  }
  size_t off = 0;
  while (off < len) {
    DWORD chunk = (len - off > 2147483647u) ? 2147483647u : (DWORD)(len - off);
    DWORD nw = 0;
    if (!WriteFile(h, data + off, chunk, &nw, NULL)) {
      DWORD e = GetLastError();
      CloseHandle(h);
      tynel_win_set_err(e, out_code, out_err);
      return 0;
    }
    off += (size_t)nw;
  }
  if (!CloseHandle(h)) {
    tynel_win_set_err(GetLastError(), out_code, out_err);
    return 0;
  }
  return 1;
#endif
}

static uint8_t tynel_fs_write_text_file_raw(TynelString p, TynelString content, TynelString* out_code, TynelString* out_err) {
  size_t len = 0;
  uint8_t* u8 = tynel_string_to_utf8_cstr(content, &len);
  uint8_t ok = tynel_fs_write_bytes_impl(p, u8, len, 0, out_code, out_err);
  return ok;
}

static uint8_t tynel_fs_append_text_file_raw(TynelString p, TynelString content, TynelString* out_code, TynelString* out_err) {
  size_t len = 0;
  uint8_t* u8 = tynel_string_to_utf8_cstr(content, &len);
  uint8_t ok = tynel_fs_write_bytes_impl(p, u8, len, 1, out_code, out_err);
  return ok;
}

static uint8_t tynel_fs_write_bytes_file_raw(TynelString p, TynelBytes* data, TynelString* out_code, TynelString* out_err) {
  const uint8_t* ptr = (data && data->data) ? (const uint8_t*)data->data : (const uint8_t*)"";
  size_t len = data ? (size_t)data->length : 0u;
  return tynel_fs_write_bytes_impl(p, ptr, len, 0, out_code, out_err);
}

static uint8_t tynel_fs_exists_raw(TynelString p, uint8_t* out_val, TynelString* out_code, TynelString* out_err) {
  *out_val = 0;
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  struct stat st;
  if (stat(path, &st) != 0) {
    int e = errno;
    if (e == ENOENT) {
      *out_val = 0;
      return 1;
    }
    tynel_fs_set_errno(e, out_code, out_err);
    return 0;
  }
  *out_val = 1;
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  DWORD attrs = GetFileAttributesW(wpath);
  free(wpath);
  if (attrs == INVALID_FILE_ATTRIBUTES) {
    DWORD e = GetLastError();
    if (e == ERROR_FILE_NOT_FOUND || e == ERROR_PATH_NOT_FOUND || e == ERROR_INVALID_DRIVE) {
      *out_val = 0;
      return 1;
    }
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  *out_val = 1;
  return 1;
#endif
}

static uint8_t tynel_fs_stat_raw(
    TynelString p,
    uint8_t* out_is_file,
    uint8_t* out_is_dir,
    double* out_size,
    TynelString* out_code,
    TynelString* out_err) {
  *out_is_file = 0;
  *out_is_dir = 0;
  *out_size = 0.0;
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  struct stat st;
  if (stat(path, &st) != 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  *out_is_file = S_ISREG(st.st_mode) ? 1 : 0;
  *out_is_dir = S_ISDIR(st.st_mode) ? 1 : 0;
  *out_size = (double)st.st_size;
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  WIN32_FILE_ATTRIBUTE_DATA fad;
  BOOL ok = GetFileAttributesExW(wpath, GetFileExInfoStandard, &fad);
  free(wpath);
  if (!ok) {
    tynel_win_set_err(GetLastError(), out_code, out_err);
    return 0;
  }
  uint8_t is_dir = (fad.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) ? 1 : 0;
  *out_is_dir = is_dir;
  *out_is_file = is_dir ? 0 : 1;
  uint64_t sz = ((uint64_t)fad.nFileSizeHigh << 32) | (uint64_t)fad.nFileSizeLow;
  *out_size = (double)sz;
  return 1;
#endif
}

static uint8_t tynel_fs_read_dir_raw(
    TynelString p,
    TynelSlice* out_val,
    TynelString* out_code,
    TynelString* out_err) {
  *out_val = (TynelSlice){ NULL, 0, 0 };
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  struct stat st;
  if (stat(path, &st) == 0 && !S_ISDIR(st.st_mode)) {
    *out_code = tynel_ascii_to_string("ENOTDIR");
    *out_err = tynel_ascii_to_string("not a directory");
    return 0;
  }
  DIR* d = opendir(path);
  if (!d) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  int32_t cap = 16;
  int32_t count = 0;
  TynelString* items = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  if (!items) tynel_data_error();
  for (;;) {
    errno = 0;
    struct dirent* ent = readdir(d);
    if (!ent) {
      if (errno != 0) {
        int e = errno;
        closedir(d);
        free(items);
        tynel_fs_set_errno(e, out_code, out_err);
        return 0;
      }
      break;
    }
    if (strcmp(ent->d_name, ".") == 0 || strcmp(ent->d_name, "..") == 0) continue;
    if (count >= cap) {
      cap *= 2;
      items = (TynelString*)realloc(items, (size_t)cap * sizeof(TynelString));
      if (!items) tynel_data_error();
    }
    items[count++] = tynel_utf8_to_string_lossy((const uint8_t*)ent->d_name, strlen(ent->d_name));
  }
  closedir(d);
  if (count > 1) {
    qsort(items, (size_t)count, sizeof(TynelString), tynel_qsort_str_cmp);
  }
  if (count > 0) {
    TynelString* out_arr = (TynelString*)tynel_alloc((size_t)count * sizeof(TynelString), 0);
    memcpy(out_arr, items, (size_t)count * sizeof(TynelString));
    out_val->data = out_arr;
    out_val->length = count;
    out_val->capacity = count;
  }
  free(items);
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  DWORD attrs = GetFileAttributesW(wpath);
  if (attrs == INVALID_FILE_ATTRIBUTES) {
    DWORD e = GetLastError();
    free(wpath);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  if (!(attrs & FILE_ATTRIBUTE_DIRECTORY)) {
    free(wpath);
    *out_code = tynel_ascii_to_string("ENOTDIR");
    *out_err = tynel_ascii_to_string("not a directory");
    return 0;
  }
  size_t plen = wcslen(wpath);
  wchar_t* pattern = (wchar_t*)malloc((plen + 3u) * sizeof(wchar_t));
  if (!pattern) tynel_data_error();
  memcpy(pattern, wpath, plen * sizeof(wchar_t));
  free(wpath);
  size_t pos = plen;
  if (pos > 0 && pattern[pos - 1] != L'\\' && pattern[pos - 1] != L'/') {
    pattern[pos++] = L'\\';
  }
  pattern[pos++] = L'*';
  pattern[pos] = L'\0';
  WIN32_FIND_DATAW ffd;
  HANDLE hf = FindFirstFileW(pattern, &ffd);
  free(pattern);
  if (hf == INVALID_HANDLE_VALUE) {
    DWORD e = GetLastError();
    if (e == ERROR_FILE_NOT_FOUND) return 1;
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  int32_t cap = 16;
  int32_t count = 0;
  TynelString* items = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  if (!items) tynel_data_error();
  do {
    if ((ffd.cFileName[0] == L'.' && ffd.cFileName[1] == L'\0') ||
        (ffd.cFileName[0] == L'.' && ffd.cFileName[1] == L'.' && ffd.cFileName[2] == L'\0')) {
      continue;
    }
    if (count >= cap) {
      cap *= 2;
      items = (TynelString*)realloc(items, (size_t)cap * sizeof(TynelString));
      if (!items) tynel_data_error();
    }
    items[count++] = tynel_win_wide_to_string(ffd.cFileName, (int32_t)wcslen(ffd.cFileName));
  } while (FindNextFileW(hf, &ffd));
  FindClose(hf);
  if (count > 1) {
    qsort(items, (size_t)count, sizeof(TynelString), tynel_qsort_str_cmp);
  }
  if (count > 0) {
    TynelString* out_arr = (TynelString*)tynel_alloc((size_t)count * sizeof(TynelString), 0);
    memcpy(out_arr, items, (size_t)count * sizeof(TynelString));
    out_val->data = out_arr;
    out_val->length = count;
    out_val->capacity = count;
  }
  free(items);
  return 1;
#endif
}

static uint8_t tynel_fs_mkdir_raw(TynelString p, TynelString* out_code, TynelString* out_err) {
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  if (mkdir(path, 0755) != 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  BOOL ok = CreateDirectoryW(wpath, NULL);
  free(wpath);
  if (!ok) {
    tynel_win_set_err(GetLastError(), out_code, out_err);
    return 0;
  }
  return 1;
#endif
}

static uint8_t tynel_fs_mkdir_all_raw(TynelString p, TynelString* out_code, TynelString* out_err) {
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  size_t len = strlen(path);
  for (size_t i = 1; i <= len; i++) {
    if (path[i] == '/' || path[i] == '\0') {
      char saved = path[i];
      path[i] = '\0';
      if (path[0] != '\0' && strcmp(path, "/") != 0) {
        if (mkdir(path, 0755) != 0 && errno != EEXIST) {
          tynel_fs_set_errno(errno, out_code, out_err);
                return 0;
        }
        if (errno == EEXIST) {
          struct stat st;
          if (stat(path, &st) == 0 && !S_ISDIR(st.st_mode)) {
            *out_code = tynel_ascii_to_string("ENOTDIR");
            *out_err = tynel_ascii_to_string("parent is not a directory");
                    return 0;
          }
        }
      }
      path[i] = saved;
    }
  }
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  size_t len = wcslen(wpath);
  size_t start = 0;
  if (len >= 2 && wpath[1] == L':') start = 2;
  for (size_t i = start + 1; i <= len; i++) {
    if (wpath[i] == L'/' || wpath[i] == L'\\' || wpath[i] == L'\0') {
      wchar_t saved = wpath[i];
      wpath[i] = L'\0';
      if (wpath[0] != L'\0' && !(wcslen(wpath) == 2 && wpath[1] == L':') &&
          !(wcslen(wpath) == 1 && (wpath[0] == L'/' || wpath[0] == L'\\'))) {
        if (!CreateDirectoryW(wpath, NULL)) {
          DWORD e = GetLastError();
          if (e == ERROR_ALREADY_EXISTS) {
            DWORD attrs = GetFileAttributesW(wpath);
            if (attrs != INVALID_FILE_ATTRIBUTES && !(attrs & FILE_ATTRIBUTE_DIRECTORY)) {
              free(wpath);
              *out_code = tynel_ascii_to_string("ENOTDIR");
              *out_err = tynel_ascii_to_string("parent is not a directory");
              return 0;
            }
          } else {
            free(wpath);
            tynel_win_set_err(e, out_code, out_err);
            return 0;
          }
        }
      }
      wpath[i] = saved;
    }
  }
  free(wpath);
  return 1;
#endif
}

static uint8_t tynel_fs_remove_raw(TynelString p, TynelString* out_code, TynelString* out_err) {
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  if (remove(path) != 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  DWORD attrs = GetFileAttributesW(wpath);
  if (attrs == INVALID_FILE_ATTRIBUTES) {
    DWORD e = GetLastError();
    free(wpath);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  BOOL ok = (attrs & FILE_ATTRIBUTE_DIRECTORY) ? RemoveDirectoryW(wpath) : DeleteFileW(wpath);
  DWORD e = ok ? 0 : GetLastError();
  free(wpath);
  if (!ok) {
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  return 1;
#endif
}

#ifndef _WIN32
static int tynel_fs_remove_all_cstr(const char* path, TynelString* out_code, TynelString* out_err) {
  struct stat st;
  if (lstat(path, &st) != 0) {
    if (errno == ENOENT) return 1;
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  if (!S_ISDIR(st.st_mode)) {
    if (unlink(path) != 0 && errno != ENOENT) {
      tynel_fs_set_errno(errno, out_code, out_err);
      return 0;
    }
    return 1;
  }
  DIR* d = opendir(path);
  if (!d) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  size_t plen = strlen(path);
  for (;;) {
    struct dirent* ent = readdir(d);
    if (!ent) break;
    if (strcmp(ent->d_name, ".") == 0 || strcmp(ent->d_name, "..") == 0) continue;
    size_t nlen = strlen(ent->d_name);
    char* child = (char*)malloc(plen + 1u + nlen + 1u);
    if (!child) tynel_data_error();
    memcpy(child, path, plen);
    child[plen] = '/';
    memcpy(child + plen + 1u, ent->d_name, nlen + 1u);
    int ok = tynel_fs_remove_all_cstr(child, out_code, out_err);
    free(child);
    if (!ok) {
      closedir(d);
      return 0;
    }
  }
  closedir(d);
  if (rmdir(path) != 0 && errno != ENOENT) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  return 1;
}
#endif

static uint8_t tynel_fs_remove_all_raw(TynelString p, TynelString* out_code, TynelString* out_err) {
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  uint8_t ok = tynel_fs_remove_all_cstr(path, out_code, out_err) ? 1 : 0;
  return ok;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  uint8_t ok = tynel_fs_remove_all_w(wpath, out_code, out_err) ? 1 : 0;
  free(wpath);
  return ok;
#endif
}

static uint8_t tynel_fs_rename_raw(TynelString oldp, TynelString newp, TynelString* out_code, TynelString* out_err) {
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* old_c = NULL;
  char* new_c = NULL;
  if (!tynel_fs_check_path(oldp, &old_c, out_code, out_err)) return 0;
  if (!tynel_fs_check_path(newp, &new_c, out_code, out_err)) {
    return 0;
  }
#ifndef _WIN32
  if (rename(old_c, new_c) != 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  return 1;
#else
  wchar_t* wold = tynel_win_utf8_to_wide(old_c);
  wchar_t* wnew = tynel_win_utf8_to_wide(new_c);
  BOOL ok = MoveFileExW(wold, wnew, MOVEFILE_REPLACE_EXISTING);
  DWORD e = ok ? 0 : GetLastError();
  free(wold);
  free(wnew);
  if (!ok) {
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  return 1;
#endif
}

static uint8_t tynel_fs_copy_file_raw(TynelString src, TynelString dst, TynelString* out_code, TynelString* out_err) {
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* src_c = NULL;
  char* dst_c = NULL;
  if (!tynel_fs_check_path(src, &src_c, out_code, out_err)) return 0;
  if (!tynel_fs_check_path(dst, &dst_c, out_code, out_err)) {
    return 0;
  }
#ifndef _WIN32
  int sfd = open(src_c, O_RDONLY);
  if (sfd < 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  struct stat st;
  if (fstat(sfd, &st) != 0) {
    int e = errno;
    close(sfd);
    tynel_fs_set_errno(e, out_code, out_err);
    return 0;
  }
  if (S_ISDIR(st.st_mode)) {
    close(sfd);
    *out_code = tynel_ascii_to_string("EISDIR");
    *out_err = tynel_ascii_to_string("cannot copy directory");
    return 0;
  }
  int dfd = open(dst_c, O_CREAT | O_WRONLY | O_TRUNC, 0644);
  if (dfd < 0) {
    int e = errno;
    close(sfd);
    tynel_fs_set_errno(e, out_code, out_err);
    return 0;
  }
  uint8_t buf[8192];
  for (;;) {
    ssize_t nr = read(sfd, buf, sizeof(buf));
    if (nr < 0) {
      if (errno == EINTR) continue;
      int e = errno;
      close(sfd);
      close(dfd);
          tynel_fs_set_errno(e, out_code, out_err);
      return 0;
    }
    if (nr == 0) break;
    ssize_t off = 0;
    while (off < nr) {
      ssize_t nw = write(dfd, buf + off, (size_t)(nr - off));
      if (nw < 0) {
        if (errno == EINTR) continue;
        int e = errno;
        close(sfd);
        close(dfd);
                tynel_fs_set_errno(e, out_code, out_err);
        return 0;
      }
      off += nw;
    }
  }
  close(sfd);
  if (close(dfd) != 0) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  return 1;
#else
  wchar_t* wsrc = tynel_win_utf8_to_wide(src_c);
  DWORD attrs = GetFileAttributesW(wsrc);
  if (attrs == INVALID_FILE_ATTRIBUTES) {
    DWORD e = GetLastError();
    free(wsrc);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  if (attrs & FILE_ATTRIBUTE_DIRECTORY) {
    free(wsrc);
    *out_code = tynel_ascii_to_string("EISDIR");
    *out_err = tynel_ascii_to_string("cannot copy directory");
    return 0;
  }
  wchar_t* wdst = tynel_win_utf8_to_wide(dst_c);
  BOOL ok = CopyFileW(wsrc, wdst, FALSE);
  DWORD e = ok ? 0 : GetLastError();
  free(wsrc);
  free(wdst);
  if (!ok) {
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  return 1;
#endif
}

static uint8_t tynel_fs_cwd_raw(TynelString* out_val, TynelString* out_code, TynelString* out_err) {
  *out_val = (TynelString){ NULL, 0 };
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
#ifndef _WIN32
  size_t cap = 1024;
  char* buf = (char*)malloc(cap);
  if (!buf) tynel_data_error();
  while (!getcwd(buf, cap)) {
    if (errno == ERANGE && cap < 65536u) {
      cap *= 2u;
      buf = (char*)realloc(buf, cap);
      if (!buf) tynel_data_error();
      continue;
    }
    tynel_fs_set_errno(errno, out_code, out_err);
    free(buf);
    return 0;
  }
  *out_val = tynel_utf8_to_string_lossy((const uint8_t*)buf, strlen(buf));
  free(buf);
  return 1;
#else
  DWORD need = GetCurrentDirectoryW(0, NULL);
  if (need == 0) {
    tynel_win_set_err(GetLastError(), out_code, out_err);
    return 0;
  }
  wchar_t* wbuf = (wchar_t*)malloc((size_t)(need + 1u) * sizeof(wchar_t));
  if (!wbuf) tynel_data_error();
  DWORD got = GetCurrentDirectoryW(need + 1u, wbuf);
  if (got == 0) {
    DWORD e = GetLastError();
    free(wbuf);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  *out_val = tynel_win_wide_to_string(wbuf, (int32_t)got);
  free(wbuf);
  return 1;
#endif
}

static uint8_t tynel_fs_realpath_raw(TynelString p, TynelString* out_val, TynelString* out_code, TynelString* out_err) {
  *out_val = (TynelString){ NULL, 0 };
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  char* resolved = realpath(path, NULL);
  if (!resolved) {
    tynel_fs_set_errno(errno, out_code, out_err);
    return 0;
  }
  *out_val = tynel_utf8_to_string_lossy((const uint8_t*)resolved, strlen(resolved));
  free(resolved);
  return 1;
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  if (GetFileAttributesW(wpath) == INVALID_FILE_ATTRIBUTES) {
    DWORD e = GetLastError();
    free(wpath);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  DWORD need = GetFullPathNameW(wpath, 0, NULL, NULL);
  if (need == 0) {
    DWORD e = GetLastError();
    free(wpath);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  wchar_t* wfull = (wchar_t*)malloc((size_t)(need + 1u) * sizeof(wchar_t));
  if (!wfull) tynel_data_error();
  DWORD got = GetFullPathNameW(wpath, need + 1u, wfull, NULL);
  free(wpath);
  if (got == 0) {
    DWORD e = GetLastError();
    free(wfull);
    tynel_win_set_err(e, out_code, out_err);
    return 0;
  }
  *out_val = tynel_win_wide_to_string(wfull, (int32_t)got);
  free(wfull);
  return 1;
#endif
}

static uint8_t tynel_fs_symlink_target_raw(TynelString p, TynelString* out_val, TynelString* out_code, TynelString* out_err) {
  *out_val = (TynelString){ NULL, 0 };
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* path = NULL;
  if (!tynel_fs_check_path(p, &path, out_code, out_err)) return 0;
#ifndef _WIN32
  size_t cap = 256;
  char* buf = (char*)malloc(cap);
  if (!buf) tynel_data_error();
  for (;;) {
    ssize_t n = readlink(path, buf, cap);
    if (n < 0) {
      tynel_fs_set_errno(errno, out_code, out_err);
      free(buf);
        return 0;
    }
    if ((size_t)n < cap) {
      *out_val = tynel_utf8_to_string_lossy((const uint8_t*)buf, (size_t)n);
      free(buf);
        return 1;
    }
    cap *= 2u;
    buf = (char*)realloc(buf, cap);
    if (!buf) tynel_data_error();
  }
#else
  wchar_t* wpath = tynel_win_utf8_to_wide(path);
  DWORD attrs = GetFileAttributesW(wpath);
  free(wpath);
  if (attrs == INVALID_FILE_ATTRIBUTES) {
    tynel_win_set_err(GetLastError(), out_code, out_err);
    return 0;
  }
  *out_code = tynel_ascii_to_string("EINVAL");
  *out_err = tynel_ascii_to_string("not a symbolic link");
  return 0;
#endif
}

static uint8_t tynel_fs_make_temp_dir_raw(
    TynelString dir,
    TynelString prefix,
    TynelString* out_val,
    TynelString* out_code,
    TynelString* out_err) {
  *out_val = (TynelString){ NULL, 0 };
  *out_code = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  char* dir_c = NULL;
  char* pre_c = NULL;
  if (!tynel_fs_check_no_nul(dir, &dir_c, out_code, out_err)) return 0;
  if (!tynel_fs_check_no_nul(prefix, &pre_c, out_code, out_err)) {
    return 0;
  }
#ifndef _WIN32
  const char* base = dir_c[0] != '\0' ? dir_c : getenv("TMPDIR");
  if (!base || base[0] == '\0') base = "/tmp";
  size_t blen = strlen(base);
  while (blen > 1 && base[blen - 1] == '/') blen--;
  size_t plen = strlen(pre_c);
  char* tmpl = (char*)malloc(blen + 1u + plen + 32u + 1u);
  if (!tmpl) tynel_data_error();
  memcpy(tmpl, base, blen);
  size_t pos = blen;
  if (blen == 0 || tmpl[pos - 1] != '/') tmpl[pos++] = '/';
  if (plen > 0) {
    memcpy(tmpl + pos, pre_c, plen);
    pos += plen;
  }
  static uint64_t tynel_tmp_seq = 0;
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  uint64_t seed = ((uint64_t)getpid() << 32) ^ (uint64_t)ts.tv_nsec ^ (uint64_t)ts.tv_sec;
  int created_ok = 0;
  int last_errno = EEXIST;
  for (int attempt = 0; attempt < 256; attempt++) {
    uint64_t r = seed ^ (++tynel_tmp_seq * 2654435761ULL);
    snprintf(tmpl + pos, 32u, "%06x", (unsigned)(r & 0xFFFFFFu));
    if (mkdir(tmpl, 0700) == 0) {
      created_ok = 1;
      break;
    }
    last_errno = errno;
    if (last_errno != EEXIST) break;
  }
  if (!created_ok) {
    tynel_fs_set_errno(last_errno, out_code, out_err);
    free(tmpl);
    return 0;
  }
  *out_val = tynel_utf8_to_string_lossy((const uint8_t*)tmpl, strlen(tmpl));
  free(tmpl);
  return 1;
#else
  wchar_t* wbase = NULL;
  if (dir_c[0] != '\0') {
    wbase = tynel_win_utf8_to_wide(dir_c);
  } else {
    DWORD tlen = GetTempPathW(0, NULL);
    wbase = (wchar_t*)malloc((size_t)(tlen + 2u) * sizeof(wchar_t));
    if (!wbase) tynel_data_error();
    GetTempPathW(tlen + 1u, wbase);
  }
  size_t blen = wcslen(wbase);
  while (blen > 1 && (wbase[blen - 1] == L'\\' || wbase[blen - 1] == L'/') &&
         !(blen == 3 && wbase[1] == L':')) {
    blen--;
  }
  wchar_t* wpre = tynel_win_utf8_to_wide(pre_c);
  size_t plen = wcslen(wpre);
  wchar_t* tmpl = (wchar_t*)malloc((blen + 2u + plen + 32u) * sizeof(wchar_t));
  if (!tmpl) tynel_data_error();
  memcpy(tmpl, wbase, blen * sizeof(wchar_t));
  size_t pos = blen;
  if (pos > 0 && tmpl[pos - 1] != L'\\' && tmpl[pos - 1] != L'/') tmpl[pos++] = L'\\';
  if (plen > 0) {
    memcpy(tmpl + pos, wpre, plen * sizeof(wchar_t));
    pos += plen;
  }
  free(wbase);
  free(wpre);
  static uint64_t tynel_tmp_seq = 0;
  uint64_t seed = ((uint64_t)GetCurrentProcessId() << 32) ^ (uint64_t)GetTickCount64();
  int created_ok = 0;
  DWORD last_err = ERROR_ALREADY_EXISTS;
  for (int attempt = 0; attempt < 256; attempt++) {
    uint64_t r = seed ^ (++tynel_tmp_seq * 2654435761ULL);
    swprintf(tmpl + pos, 32u, L"%06x", (unsigned)(r & 0xFFFFFFu));
    if (CreateDirectoryW(tmpl, NULL)) {
      created_ok = 1;
      break;
    }
    last_err = GetLastError();
    if (last_err != ERROR_ALREADY_EXISTS) break;
  }
  if (!created_ok) {
    tynel_win_set_err(last_err, out_code, out_err);
    free(tmpl);
    return 0;
  }
  *out_val = tynel_win_wide_to_string(tmpl, (int32_t)wcslen(tmpl));
  free(tmpl);
  return 1;
#endif
}

/* ------------------------------------------------------------------ */
/* @tynel/process: get_env / env_keys / cwd / exec                    */
/* ------------------------------------------------------------------ */

static uint8_t tynel_process_get_env_raw(TynelString name, TynelString* out_val) {
  *out_val = (TynelString){ NULL, 0 };
  for (int32_t i = 0; i < name.length; i++) {
    if (name.data[i] == 0) return 0;
  }
  size_t len = 0;
  uint8_t* u8 = tynel_string_to_utf8_cstr(name, &len);
#ifndef _WIN32
  const char* val = getenv((const char*)u8);
  if (!val) return 0;
  *out_val = tynel_utf8_to_string_lossy((const uint8_t*)val, strlen(val));
  return 1;
#else
  wchar_t* wname = tynel_win_utf8_to_wide((const char*)u8);
  DWORD need = GetEnvironmentVariableW(wname, NULL, 0);
  if (need == 0) {
    DWORD e = GetLastError();
    free(wname);
    if (e == ERROR_ENVVAR_NOT_FOUND) return 0;
    *out_val = (TynelString){ NULL, 0 };
    return 1;
  }
  wchar_t* wval = (wchar_t*)malloc((size_t)(need + 1u) * sizeof(wchar_t));
  if (!wval) tynel_data_error();
  DWORD got = GetEnvironmentVariableW(wname, wval, need + 1u);
  free(wname);
  *out_val = tynel_win_wide_to_string(wval, (int32_t)got);
  free(wval);
  return 1;
#endif
}

static TynelSlice tynel_process_env_keys(void) {
#ifndef _WIN32
  if (!environ) return (TynelSlice){ NULL, 0, 0 };
  int32_t cap = 32;
  int32_t count = 0;
  TynelString* keys = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  if (!keys) tynel_data_error();
  for (char** ep = environ; *ep != NULL; ep++) {
    const char* eq = strchr(*ep, '=');
    if (!eq || eq == *ep) continue;
    size_t klen = (size_t)(eq - *ep);
    TynelString k = tynel_utf8_to_string_lossy((const uint8_t*)(*ep), klen);
    int dup = 0;
    for (int32_t i = 0; i < count; i++) {
      if (tynel_str_eq(keys[i], k)) {
        dup = 1;
        break;
      }
    }
    if (dup) continue;
    if (count >= cap) {
      cap *= 2;
      keys = (TynelString*)realloc(keys, (size_t)cap * sizeof(TynelString));
      if (!keys) tynel_data_error();
    }
    keys[count++] = k;
  }
  if (count > 1) qsort(keys, (size_t)count, sizeof(TynelString), tynel_qsort_str_cmp);
  TynelSlice out = { NULL, count, count };
  if (count > 0) {
    TynelString* arr = (TynelString*)tynel_alloc((size_t)count * sizeof(TynelString), 0);
    memcpy(arr, keys, (size_t)count * sizeof(TynelString));
    out.data = arr;
  }
  free(keys);
  return out;
#else
  LPWCH env_block = GetEnvironmentStringsW();
  if (!env_block) return (TynelSlice){ NULL, 0, 0 };
  int32_t cap = 32;
  int32_t count = 0;
  TynelString* keys = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  if (!keys) tynel_data_error();
  for (const wchar_t* p = env_block; *p != L'\0'; p += wcslen(p) + 1u) {
    const wchar_t* eq = wcschr(p, L'=');
    if (!eq || eq == p) continue;
    TynelString k = tynel_win_wide_to_string(p, (int32_t)(eq - p));
    int dup = 0;
    for (int32_t i = 0; i < count; i++) {
      if (tynel_str_eq(keys[i], k)) { dup = 1; break; }
    }
    if (dup) continue;
    if (count >= cap) {
      cap *= 2;
      keys = (TynelString*)realloc(keys, (size_t)cap * sizeof(TynelString));
      if (!keys) tynel_data_error();
    }
    keys[count++] = k;
  }
  FreeEnvironmentStringsW(env_block);
  if (count > 1) qsort(keys, (size_t)count, sizeof(TynelString), tynel_qsort_str_cmp);
  TynelSlice out = { NULL, count, count };
  if (count > 0) {
    TynelString* arr = (TynelString*)tynel_alloc((size_t)count * sizeof(TynelString), 0);
    memcpy(arr, keys, (size_t)count * sizeof(TynelString));
    out.data = arr;
  }
  free(keys);
  return out;
#endif
}

static uint8_t tynel_process_cwd_raw(TynelString* out_val, TynelString* out_err) {
  TynelString code = { NULL, 0 };
  return tynel_fs_cwd_raw(out_val, &code, out_err);
}

static uint8_t tynel_process_exec_raw(
    TynelString program,
    TynelSlice args,
    TynelString cwd,
    TynelSlice env,
    uint8_t clear_env,
    TynelString stdin_str,
    double timeout_ms,
    double* out_exit_code,
    TynelString* out_stdout,
    TynelString* out_stderr,
    uint8_t* out_timed_out,
    TynelString* out_err) {
  if (!isfinite(timeout_ms) || trunc(timeout_ms) != timeout_ms || timeout_ms < 0.0 || timeout_ms > 9223372036854.0) {
    tynel_data_error();
  }
  *out_exit_code = -1.0;
  *out_stdout = (TynelString){ NULL, 0 };
  *out_stderr = (TynelString){ NULL, 0 };
  *out_timed_out = 0;
  *out_err = (TynelString){ NULL, 0 };

  if (program.length == 0) {
    *out_err = tynel_ascii_to_string("program cannot be empty");
    return 0;
  }

  size_t prog_len = 0;
  char* prog_c = (char*)tynel_string_to_utf8_cstr(program, &prog_len);
  const TynelString* arg_arr = (const TynelString*)args.data;
  char** argv_exec = (char**)calloc((size_t)args.length + 2u, sizeof(char*));
  if (!argv_exec) tynel_data_error();
  argv_exec[0] = prog_c;
  for (int32_t i = 0; i < args.length; i++) {
    size_t alen = 0;
    argv_exec[i + 1] = (char*)tynel_string_to_utf8_cstr(arg_arr[i], &alen);
  }
  argv_exec[args.length + 1] = NULL;

  const TynelString* env_arr = (const TynelString*)env.data;
  char** extra_env = NULL;
  if (env.length > 0) {
    extra_env = (char**)calloc((size_t)env.length, sizeof(char*));
    if (!extra_env) tynel_data_error();
    for (int32_t i = 0; i < env.length; i++) {
      size_t elen = 0;
      char* es = (char*)tynel_string_to_utf8_cstr(env_arr[i], &elen);
      const char* eq = strchr(es, '=');
      if (!eq || eq == es) {
                free(extra_env);
            free(argv_exec);
        *out_err = tynel_ascii_to_string("env entry must be KEY=VALUE");
        return 0;
      }
      extra_env[i] = es;
    }
  }

#ifndef _WIN32
  char* cwd_c = NULL;
  if (cwd.length > 0) {
    size_t clen = 0;
    cwd_c = (char*)tynel_string_to_utf8_cstr(cwd, &clen);
  }
  size_t stdin_len = 0;
  uint8_t* stdin_u8 = (stdin_str.length > 0) ? tynel_string_to_utf8_cstr(stdin_str, &stdin_len) : NULL;

  int in_pipe[2] = {-1, -1};
  int out_pipe[2] = {-1, -1};
  int err_pipe[2] = {-1, -1};
  int exec_err_pipe[2] = {-1, -1};
  if (pipe(in_pipe) != 0 || pipe(out_pipe) != 0 || pipe(err_pipe) != 0 || pipe(exec_err_pipe) != 0) {
    *out_err = tynel_ascii_to_string(strerror(errno));
    if (in_pipe[0] >= 0) { close(in_pipe[0]); close(in_pipe[1]); }
    if (out_pipe[0] >= 0) { close(out_pipe[0]); close(out_pipe[1]); }
    if (err_pipe[0] >= 0) { close(err_pipe[0]); close(err_pipe[1]); }
    if (exec_err_pipe[0] >= 0) { close(exec_err_pipe[0]); close(exec_err_pipe[1]); }
    free(extra_env);
    free(argv_exec);
    return 0;
  }
  fcntl(exec_err_pipe[1], F_SETFD, FD_CLOEXEC);

  char** child_env = NULL;
  if (clear_env || env.length > 0) {
    int32_t base_cnt = 0;
    if (!clear_env && environ) {
      while (environ[base_cnt] != NULL) base_cnt++;
    }
    child_env = (char**)calloc((size_t)(base_cnt + env.length + 1), sizeof(char*));
    if (!child_env) tynel_data_error();
    int32_t dst = 0;
    for (int32_t i = 0; i < base_cnt; i++) child_env[dst++] = environ[i];
    for (int32_t i = 0; i < env.length; i++) child_env[dst++] = extra_env[i];
    child_env[dst] = NULL;
  }

  pid_t pid = fork();
  if (pid < 0) {
    int e = errno;
    close(in_pipe[0]); close(in_pipe[1]);
    close(out_pipe[0]); close(out_pipe[1]);
    close(err_pipe[0]); close(err_pipe[1]);
    close(exec_err_pipe[0]); close(exec_err_pipe[1]);
    free(child_env);
    free(extra_env);
    free(argv_exec);
    *out_err = tynel_ascii_to_string(strerror(e));
    return 0;
  }

  if (pid == 0) {
    dup2(in_pipe[0], STDIN_FILENO);
    dup2(out_pipe[1], STDOUT_FILENO);
    dup2(err_pipe[1], STDERR_FILENO);
    close(in_pipe[0]); close(in_pipe[1]);
    close(out_pipe[0]); close(out_pipe[1]);
    close(err_pipe[0]); close(err_pipe[1]);
    close(exec_err_pipe[0]);
    if (cwd_c && chdir(cwd_c) != 0) {
      int e = errno;
      ssize_t ign = write(exec_err_pipe[1], &e, sizeof(e));
      (void)ign;
      _exit(127);
    }
    if (child_env) {
      environ = child_env;
    }
    execvp(prog_c, argv_exec);
    int e = errno;
    ssize_t ign = write(exec_err_pipe[1], &e, sizeof(e));
    (void)ign;
    _exit(127);
  }

  close(in_pipe[0]);
  close(out_pipe[1]);
  close(err_pipe[1]);
  close(exec_err_pipe[1]);

  if (stdin_u8 && stdin_len > 0) {
    size_t off = 0;
    while (off < stdin_len) {
      ssize_t nw = write(in_pipe[1], stdin_u8 + off, stdin_len - off);
      if (nw <= 0) {
        if (nw < 0 && errno == EINTR) continue;
        break;
      }
      off += (size_t)nw;
    }
  }
  close(in_pipe[1]);

  fcntl(out_pipe[0], F_SETFL, O_NONBLOCK);
  fcntl(err_pipe[0], F_SETFL, O_NONBLOCK);

  size_t out_cap = 1024, out_len = 0;
  uint8_t* out_buf = (uint8_t*)malloc(out_cap);
  size_t err_cap = 1024, err_len = 0;
  uint8_t* err_buf = (uint8_t*)malloc(err_cap);
  if (!out_buf || !err_buf) tynel_data_error();

  int out_open = 1, err_open = 1;
  uint8_t timed_out = 0;
  double start_ms = tynel_time_now_ns_mono() / 1e6;

  while (out_open || err_open) {
    struct pollfd fds[2];
    nfds_t nfds = 0;
    if (out_open) {
      fds[nfds].fd = out_pipe[0];
      fds[nfds].events = POLLIN;
      fds[nfds].revents = 0;
      nfds++;
    }
    if (err_open) {
      fds[nfds].fd = err_pipe[0];
      fds[nfds].events = POLLIN;
      fds[nfds].revents = 0;
      nfds++;
    }
    int wait_ms = -1;
    if (timeout_ms > 0.0) {
      double elapsed = (tynel_time_now_ns_mono() / 1e6) - start_ms;
      double rem = timeout_ms - elapsed;
      if (rem <= 0.0) {
        timed_out = 1;
        kill(pid, SIGKILL);
        break;
      }
      wait_ms = rem > 1000000.0 ? 1000000 : (int)ceil(rem);
    }
    int pr = poll(fds, nfds, wait_ms);
    if (pr < 0) {
      if (errno == EINTR) continue;
      break;
    }
    if (pr == 0 && timeout_ms > 0.0) {
      double elapsed = (tynel_time_now_ns_mono() / 1e6) - start_ms;
      if (elapsed >= timeout_ms) {
        timed_out = 1;
        kill(pid, SIGKILL);
        break;
      }
    }
    nfds_t idx = 0;
    if (out_open) {
      if (fds[idx].revents & (POLLIN | POLLHUP | POLLERR)) {
        for (;;) {
          if (out_cap - out_len < 512u) {
            out_cap *= 2u;
            out_buf = (uint8_t*)realloc(out_buf, out_cap);
            if (!out_buf) tynel_data_error();
          }
          ssize_t nr = read(out_pipe[0], out_buf + out_len, out_cap - out_len);
          if (nr > 0) { out_len += (size_t)nr; continue; }
          if (nr == 0) { out_open = 0; break; }
          if (errno == EAGAIN || errno == EWOULDBLOCK) break;
          if (errno == EINTR) continue;
          out_open = 0;
          break;
        }
      }
      idx++;
    }
    if (err_open) {
      if (fds[idx].revents & (POLLIN | POLLHUP | POLLERR)) {
        for (;;) {
          if (err_cap - err_len < 512u) {
            err_cap *= 2u;
            err_buf = (uint8_t*)realloc(err_buf, err_cap);
            if (!err_buf) tynel_data_error();
          }
          ssize_t nr = read(err_pipe[0], err_buf + err_len, err_cap - err_len);
          if (nr > 0) { err_len += (size_t)nr; continue; }
          if (nr == 0) { err_open = 0; break; }
          if (errno == EAGAIN || errno == EWOULDBLOCK) break;
          if (errno == EINTR) continue;
          err_open = 0;
          break;
        }
      }
    }
  }
  close(out_pipe[0]);
  close(err_pipe[0]);

  int exec_errno = 0;
  ssize_t ern = read(exec_err_pipe[0], &exec_errno, sizeof(exec_errno));
  close(exec_err_pipe[0]);

  int status = 0;
  while (waitpid(pid, &status, 0) < 0 && errno == EINTR) {}

  *out_stdout = tynel_utf8_to_string_lossy(out_buf, out_len);
  *out_stderr = tynel_utf8_to_string_lossy(err_buf, err_len);
  free(out_buf);
  free(err_buf);
  free(child_env);
  free(extra_env);
  free(argv_exec);

  if (timed_out) {
    *out_timed_out = 1;
    *out_exit_code = -1.0;
    *out_err = tynel_ascii_to_string("process timed out");
    return 0;
  }
  if (ern == (ssize_t)sizeof(exec_errno) && exec_errno != 0) {
    *out_exit_code = -1.0;
    *out_err = tynel_ascii_to_string(strerror(exec_errno));
    return 0;
  }
  if (WIFEXITED(status)) {
    int code = WEXITSTATUS(status);
    *out_exit_code = (double)code;
    if (code == 0) return 1;
    *out_err = tynel_ascii_to_string("exit status nonzero");
    return 0;
  }
  *out_exit_code = -1.0;
  *out_err = tynel_ascii_to_string("process terminated by signal");
  return 0;
#else
  /* Build Windows UTF-16 command line */
  wchar_t* cmdline = NULL;
  size_t cmd_len = 0, cmd_cap = 0;
  for (int32_t i = 0; i < args.length + 1; i++) {
    if (i > 0) {
      if (cmd_len + 2u >= cmd_cap) {
        cmd_cap = (cmd_cap > 0) ? (cmd_cap * 2u) : 256u;
        cmdline = (wchar_t*)realloc(cmdline, cmd_cap * sizeof(wchar_t));
        if (!cmdline) tynel_data_error();
      }
      cmdline[cmd_len++] = L' ';
      cmdline[cmd_len] = L'\0';
    }
    wchar_t* warg = tynel_win_utf8_to_wide(argv_exec[i]);
    tynel_win_append_quoted_arg(&cmdline, &cmd_len, &cmd_cap, warg);
    free(warg);
  }
  free(argv_exec);

  wchar_t* wcwd = NULL;
  if (cwd.length > 0) {
    size_t clen = 0;
    char* cwd_c = (char*)tynel_string_to_utf8_cstr(cwd, &clen);
    wcwd = tynel_win_utf8_to_wide(cwd_c);
  }

  /* Optional UTF-16 environment block */
  wchar_t* env_block = NULL;
  if (clear_env || env.length > 0) {
    size_t ecap = 256u, elen = 0u;
    env_block = (wchar_t*)malloc(ecap * sizeof(wchar_t));
    if (!env_block) tynel_data_error();
    if (!clear_env) {
      LPWCH cur_env = GetEnvironmentStringsW();
      if (cur_env) {
        for (const wchar_t* p = cur_env; *p != L'\0'; p += wcslen(p) + 1u) {
          size_t slen = wcslen(p) + 1u;
          while (elen + slen + 2u > ecap) {
            ecap *= 2u;
            env_block = (wchar_t*)realloc(env_block, ecap * sizeof(wchar_t));
            if (!env_block) tynel_data_error();
          }
          memcpy(env_block + elen, p, slen * sizeof(wchar_t));
          elen += slen;
        }
        FreeEnvironmentStringsW(cur_env);
      }
    }
    for (int32_t i = 0; i < env.length; i++) {
      wchar_t* we = tynel_win_utf8_to_wide(extra_env[i]);
      size_t slen = wcslen(we) + 1u;
      while (elen + slen + 2u > ecap) {
        ecap *= 2u;
        env_block = (wchar_t*)realloc(env_block, ecap * sizeof(wchar_t));
        if (!env_block) tynel_data_error();
      }
      memcpy(env_block + elen, we, slen * sizeof(wchar_t));
      elen += slen;
      free(we);
    }
    if (elen == 0) env_block[elen++] = L'\0';
    env_block[elen++] = L'\0';
  }
  free(extra_env);

  SECURITY_ATTRIBUTES sa;
  memset(&sa, 0, sizeof(sa));
  sa.nLength = sizeof(sa);
  sa.bInheritHandle = TRUE;

  HANDLE in_rd = NULL, in_wr = NULL;
  HANDLE out_rd = NULL, out_wr = NULL;
  HANDLE err_rd = NULL, err_wr = NULL;
  if (!CreatePipe(&in_rd, &in_wr, &sa, 0) ||
      !CreatePipe(&out_rd, &out_wr, &sa, 0) ||
      !CreatePipe(&err_rd, &err_wr, &sa, 0)) {
    TynelString ign_code = { NULL, 0 };
    tynel_win_set_err(GetLastError(), &ign_code, out_err);
    if (in_rd) CloseHandle(in_rd);
    if (in_wr) CloseHandle(in_wr);
    if (out_rd) CloseHandle(out_rd);
    if (out_wr) CloseHandle(out_wr);
    if (err_rd) CloseHandle(err_rd);
    if (err_wr) CloseHandle(err_wr);
    free(env_block);
    free(wcwd);
    free(cmdline);
    return 0;
  }
  SetHandleInformation(in_wr, HANDLE_FLAG_INHERIT, 0);
  SetHandleInformation(out_rd, HANDLE_FLAG_INHERIT, 0);
  SetHandleInformation(err_rd, HANDLE_FLAG_INHERIT, 0);

  STARTUPINFOW si;
  PROCESS_INFORMATION pi;
  memset(&si, 0, sizeof(si));
  memset(&pi, 0, sizeof(pi));
  si.cb = sizeof(si);
  si.dwFlags = STARTF_USESTDHANDLES;
  si.hStdInput = in_rd;
  si.hStdOutput = out_wr;
  si.hStdError = err_wr;

  DWORD flags = CREATE_NO_WINDOW | (env_block ? CREATE_UNICODE_ENVIRONMENT : 0);
  BOOL started = CreateProcessW(NULL, cmdline, NULL, NULL, TRUE, flags, env_block, wcwd, &si, &pi);
  DWORD start_err = started ? 0 : GetLastError();
  free(env_block);
  free(wcwd);
  free(cmdline);
  CloseHandle(in_rd);
  CloseHandle(out_wr);
  CloseHandle(err_wr);

  if (!started) {
    CloseHandle(in_wr);
    CloseHandle(out_rd);
    CloseHandle(err_rd);
    TynelString ign_code = { NULL, 0 };
    tynel_win_set_err(start_err, &ign_code, out_err);
    return 0;
  }

  /* Write stdin and close stdin pipe */
  if (stdin_str.length > 0) {
    size_t stdin_len = 0;
    uint8_t* stdin_u8 = tynel_string_to_utf8_cstr(stdin_str, &stdin_len);
    size_t off = 0;
    while (off < stdin_len) {
      DWORD chunk = (stdin_len - off > 2147483647u) ? 2147483647u : (DWORD)(stdin_len - off);
      DWORD nw = 0;
      if (!WriteFile(in_wr, stdin_u8 + off, chunk, &nw, NULL) || nw == 0) break;
      off += (size_t)nw;
    }
  }
  CloseHandle(in_wr);

  /* Drain stdout and stderr concurrently */
  TynelWinPipeReader out_r = { out_rd, NULL, 0, 0 };
  TynelWinPipeReader err_r = { err_rd, NULL, 0, 0 };
  HANDLE th_out = (HANDLE)_beginthreadex(NULL, 0, tynel_win_pipe_reader_fn, &out_r, 0, NULL);
  HANDLE th_err = (HANDLE)_beginthreadex(NULL, 0, tynel_win_pipe_reader_fn, &err_r, 0, NULL);

  DWORD wait_ms = (timeout_ms > 0.0)
      ? (timeout_ms > 2147483647.0 ? 2147483647u : (DWORD)ceil(timeout_ms))
      : INFINITE;
  DWORD wr = WaitForSingleObject(pi.hProcess, wait_ms);
  uint8_t timed_out = 0;
  if (wr == WAIT_TIMEOUT) {
    timed_out = 1;
    TerminateProcess(pi.hProcess, 1u);
    WaitForSingleObject(pi.hProcess, 5000u);
  }
  DWORD exit_code = 0;
  GetExitCodeProcess(pi.hProcess, &exit_code);
  CloseHandle(pi.hThread);
  CloseHandle(pi.hProcess);

  if (th_out) { WaitForSingleObject(th_out, 5000u); CloseHandle(th_out); }
  if (th_err) { WaitForSingleObject(th_err, 5000u); CloseHandle(th_err); }
  CloseHandle(out_rd);
  CloseHandle(err_rd);

  *out_stdout = tynel_utf8_to_string_lossy(out_r.buf, out_r.len);
  *out_stderr = tynel_utf8_to_string_lossy(err_r.buf, err_r.len);
  free(out_r.buf);
  free(err_r.buf);

  if (timed_out) {
    *out_timed_out = 1;
    *out_exit_code = -1.0;
    *out_err = tynel_ascii_to_string("process timed out");
    return 0;
  }
  *out_exit_code = (double)exit_code;
  if (exit_code == 0) return 1;
  *out_err = tynel_ascii_to_string("exit status nonzero");
  return 0;
#endif
}

/* ------------------------------------------------------------------ */
/* @tynel/json: RFC 8259 UTF-16 parser + deterministic serializer     */
/* ------------------------------------------------------------------ */

typedef struct TynelJsonNode TynelJsonNode;
struct TynelJsonNode {
  int32_t kind; /* 0=null, 1=bool, 2=number, 3=string, 4=array, 5=object */
  uint8_t bool_val;
  double num_val;
  TynelString str_val;
  TynelJsonNode** items;
  int32_t item_count;
  TynelString* keys;
  TynelJsonNode** vals;
  int32_t entry_count;
};

static TynelJsonNode* tynel_json_node_new(int32_t kind) {
  TynelJsonNode* n = (TynelJsonNode*)tynel_arena_alloc(&tynel_global_arena, sizeof(TynelJsonNode));
  memset(n, 0, sizeof(TynelJsonNode));
  n->kind = kind;
  return n;
}

typedef struct TynelJsonParser {
  const uint16_t* units;
  int32_t len;
  int32_t pos;
  int32_t line;
  int32_t col;
  TynelString err_msg;
  int32_t err_off;
  int32_t err_line;
  int32_t err_col;
} TynelJsonParser;

static void tynel_jp_set_err_at(TynelJsonParser* p, int32_t off, int32_t line, int32_t col, const char* msg) {
  if (p->err_msg.length > 0) return;
  p->err_msg = tynel_ascii_to_string(msg);
  p->err_off = off;
  p->err_line = line;
  p->err_col = col;
}

static void tynel_jp_set_err(TynelJsonParser* p, const char* msg) {
  tynel_jp_set_err_at(p, p->pos, p->line, p->col, msg);
}

static uint16_t tynel_jp_adv(TynelJsonParser* p) {
  uint16_t u = p->units[p->pos++];
  if (u == '\n') {
    p->line++;
    p->col = 1;
  } else if (u == '\r') {
    if (p->pos < p->len && p->units[p->pos] == '\n') p->pos++;
    p->line++;
    p->col = 1;
  } else {
    p->col++;
  }
  return u;
}

static void tynel_jp_skip_ws(TynelJsonParser* p) {
  while (p->pos < p->len) {
    uint16_t u = p->units[p->pos];
    if (u == ' ' || u == '\t' || u == '\n' || u == '\r') {
      tynel_jp_adv(p);
    } else {
      break;
    }
  }
}

static TynelJsonNode* tynel_jp_parse_value(TynelJsonParser* p, int depth);

static int tynel_jp_parse_string(TynelJsonParser* p, TynelString* out_str) {
  tynel_jp_adv(p); /* '"' */
  int32_t cap = 32;
  int32_t len = 0;
  uint16_t* buf = (uint16_t*)malloc((size_t)cap * sizeof(uint16_t));
  if (!buf) tynel_data_error();

  while (p->pos < p->len) {
    uint16_t u = p->units[p->pos];
    if (u == '"') {
      tynel_jp_adv(p);
      if (len > 0) {
        uint16_t* dst = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)len * sizeof(uint16_t));
        memcpy(dst, buf, (size_t)len * sizeof(uint16_t));
        *out_str = (TynelString){ dst, len };
      } else {
        *out_str = (TynelString){ NULL, 0 };
      }
      free(buf);
      return 1;
    }
    if (u < 0x20u) {
      tynel_jp_set_err(p, "unescaped control character in JSON string");
      free(buf);
      return 0;
    }
    if (u != '\\') {
      tynel_jp_adv(p);
      if (len >= cap) {
        cap *= 2;
        buf = (uint16_t*)realloc(buf, (size_t)cap * sizeof(uint16_t));
        if (!buf) tynel_data_error();
      }
      buf[len++] = u;
      continue;
    }
    int32_t e_off = p->pos, e_line = p->line, e_col = p->col;
    tynel_jp_adv(p);
    if (p->pos >= p->len) {
      tynel_jp_set_err_at(p, e_off, e_line, e_col, "unterminated escape sequence");
      free(buf);
      return 0;
    }
    uint16_t e = tynel_jp_adv(p);
    uint16_t ch = 0;
    switch (e) {
      case '"': case '\\': case '/': ch = e; break;
      case 'b': ch = '\b'; break;
      case 'f': ch = '\f'; break;
      case 'n': ch = '\n'; break;
      case 'r': ch = '\r'; break;
      case 't': ch = '\t'; break;
      case 'u': {
        if (p->pos + 4 > p->len) {
          tynel_jp_set_err_at(p, e_off, e_line, e_col, "incomplete \\u escape");
          free(buf);
          return 0;
        }
        uint16_t code = 0;
        for (int i = 0; i < 4; i++) {
          int d = tynel_hex_nibble(p->units[p->pos]);
          if (d < 0) {
            tynel_jp_set_err(p, "invalid hex digit in \\u escape");
            free(buf);
            return 0;
          }
          tynel_jp_adv(p);
          code = (uint16_t)((code << 4) | (uint16_t)d);
        }
        ch = code;
        break;
      }
      default:
        tynel_jp_set_err_at(p, e_off, e_line, e_col, "invalid string escape");
        free(buf);
        return 0;
    }
    if (len >= cap) {
      cap *= 2;
      buf = (uint16_t*)realloc(buf, (size_t)cap * sizeof(uint16_t));
      if (!buf) tynel_data_error();
    }
    buf[len++] = ch;
  }
  tynel_jp_set_err(p, "unterminated JSON string");
  free(buf);
  return 0;
}

static TynelJsonNode* tynel_jp_parse_number(TynelJsonParser* p) {
  int32_t s_off = p->pos, s_line = p->line, s_col = p->col;
  size_t cap = 64, len = 0;
  char* buf = (char*)malloc(cap);
  if (!buf) tynel_data_error();

  #define JP_PUSH_CH(ch_val) do { \
    if (len + 2u >= cap) { cap *= 2u; buf = (char*)realloc(buf, cap); if (!buf) tynel_data_error(); } \
    buf[len++] = (char)(ch_val); \
  } while (0)

  if (p->pos < p->len && p->units[p->pos] == '-') {
    JP_PUSH_CH(tynel_jp_adv(p));
  }
  if (p->pos >= p->len) {
    tynel_jp_set_err_at(p, s_off, s_line, s_col, "missing digits after '-'");
    free(buf);
    return NULL;
  }
  if (p->units[p->pos] == '0') {
    JP_PUSH_CH(tynel_jp_adv(p));
    if (p->pos < p->len && p->units[p->pos] >= '0' && p->units[p->pos] <= '9') {
      tynel_jp_set_err(p, "leading zero in JSON number");
      free(buf);
      return NULL;
    }
  } else if (p->units[p->pos] >= '1' && p->units[p->pos] <= '9') {
    JP_PUSH_CH(tynel_jp_adv(p));
    while (p->pos < p->len && p->units[p->pos] >= '0' && p->units[p->pos] <= '9') {
      JP_PUSH_CH(tynel_jp_adv(p));
    }
  } else {
    tynel_jp_set_err(p, "invalid JSON number");
    free(buf);
    return NULL;
  }
  if (p->pos < p->len && p->units[p->pos] == '.') {
    JP_PUSH_CH(tynel_jp_adv(p));
    if (p->pos >= p->len || p->units[p->pos] < '0' || p->units[p->pos] > '9') {
      tynel_jp_set_err(p, "missing fraction digits");
      free(buf);
      return NULL;
    }
    while (p->pos < p->len && p->units[p->pos] >= '0' && p->units[p->pos] <= '9') {
      JP_PUSH_CH(tynel_jp_adv(p));
    }
  }
  if (p->pos < p->len && (p->units[p->pos] == 'e' || p->units[p->pos] == 'E')) {
    JP_PUSH_CH(tynel_jp_adv(p));
    if (p->pos < p->len && (p->units[p->pos] == '+' || p->units[p->pos] == '-')) {
      JP_PUSH_CH(tynel_jp_adv(p));
    }
    if (p->pos >= p->len || p->units[p->pos] < '0' || p->units[p->pos] > '9') {
      tynel_jp_set_err(p, "missing exponent digits");
      free(buf);
      return NULL;
    }
    while (p->pos < p->len && p->units[p->pos] >= '0' && p->units[p->pos] <= '9') {
      JP_PUSH_CH(tynel_jp_adv(p));
    }
  }
  #undef JP_PUSH_CH
  buf[len] = '\0';
  char* endp = NULL;
  errno = 0;
  double num = strtod(buf, &endp);
  int bad = (errno == ERANGE && !isfinite(num)) || endp != buf + len || !isfinite(num);
  free(buf);
  if (bad) {
    tynel_jp_set_err_at(p, s_off, s_line, s_col, "number out of binary64 range");
    return NULL;
  }
  TynelJsonNode* n = tynel_json_node_new(2);
  n->num_val = num;
  return n;
}

static TynelJsonNode* tynel_jp_parse_literal(TynelJsonParser* p, const char* lit, int32_t kind, uint8_t bval) {
  int32_t s_off = p->pos, s_line = p->line, s_col = p->col;
  for (size_t i = 0; lit[i] != '\0'; i++) {
    if (p->pos >= p->len || p->units[p->pos] != (uint16_t)(unsigned char)lit[i]) {
      tynel_jp_set_err_at(p, s_off, s_line, s_col, "invalid JSON literal");
      return NULL;
    }
    tynel_jp_adv(p);
  }
  TynelJsonNode* n = tynel_json_node_new(kind);
  n->bool_val = bval;
  return n;
}

static TynelJsonNode* tynel_jp_parse_array(TynelJsonParser* p, int depth) {
  if (depth + 1 > TYNEL_JSON_MAX_DEPTH) {
    tynel_jp_set_err(p, "JSON nesting depth exceeds 1024");
    return NULL;
  }
  tynel_jp_adv(p); /* '[' */
  tynel_jp_skip_ws(p);
  TynelJsonNode* arr = tynel_json_node_new(4);
  if (p->pos < p->len && p->units[p->pos] == ']') {
    tynel_jp_adv(p);
    return arr;
  }
  int32_t cap = 8, count = 0;
  TynelJsonNode** items = (TynelJsonNode**)malloc((size_t)cap * sizeof(TynelJsonNode*));
  if (!items) tynel_data_error();
  for (;;) {
    TynelJsonNode* el = tynel_jp_parse_value(p, depth + 1);
    if (!el) {
      free(items);
      return NULL;
    }
    if (count >= cap) {
      cap *= 2;
      items = (TynelJsonNode**)realloc(items, (size_t)cap * sizeof(TynelJsonNode*));
      if (!items) tynel_data_error();
    }
    items[count++] = el;
    tynel_jp_skip_ws(p);
    if (p->pos >= p->len) {
      tynel_jp_set_err(p, "unterminated JSON array");
      free(items);
      return NULL;
    }
    uint16_t ch = p->units[p->pos];
    if (ch == ',') {
      tynel_jp_adv(p);
    } else if (ch == ']') {
      tynel_jp_adv(p);
      arr->items = (TynelJsonNode**)tynel_arena_alloc(&tynel_global_arena, (size_t)count * sizeof(TynelJsonNode*));
      memcpy(arr->items, items, (size_t)count * sizeof(TynelJsonNode*));
      arr->item_count = count;
      free(items);
      return arr;
    } else {
      tynel_jp_set_err(p, "expected ',' or ']' in array");
      free(items);
      return NULL;
    }
  }
}

static TynelJsonNode* tynel_jp_parse_object(TynelJsonParser* p, int depth) {
  if (depth + 1 > TYNEL_JSON_MAX_DEPTH) {
    tynel_jp_set_err(p, "JSON nesting depth exceeds 1024");
    return NULL;
  }
  tynel_jp_adv(p); /* '{' */
  tynel_jp_skip_ws(p);
  TynelJsonNode* obj = tynel_json_node_new(5);
  if (p->pos < p->len && p->units[p->pos] == '}') {
    tynel_jp_adv(p);
    return obj;
  }
  int32_t cap = 8, count = 0;
  TynelString* keys = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  TynelJsonNode** vals = (TynelJsonNode**)malloc((size_t)cap * sizeof(TynelJsonNode*));
  if (!keys || !vals) tynel_data_error();
  for (;;) {
    tynel_jp_skip_ws(p);
    if (p->pos >= p->len || p->units[p->pos] != '"') {
      tynel_jp_set_err(p, "object key must be string");
      free(keys);
      free(vals);
      return NULL;
    }
    TynelString k = { NULL, 0 };
    if (!tynel_jp_parse_string(p, &k)) {
      free(keys);
      free(vals);
      return NULL;
    }
    tynel_jp_skip_ws(p);
    if (p->pos >= p->len || p->units[p->pos] != ':') {
      tynel_jp_set_err(p, "expected ':' after object key");
      free(keys);
      free(vals);
      return NULL;
    }
    tynel_jp_adv(p);
    TynelJsonNode* v = tynel_jp_parse_value(p, depth + 1);
    if (!v) {
      free(keys);
      free(vals);
      return NULL;
    }
    int32_t found = -1;
    for (int32_t i = 0; i < count; i++) {
      if (tynel_str_eq(keys[i], k)) {
        found = i;
        break;
      }
    }
    if (found >= 0) {
      vals[found] = v;
    } else {
      if (count >= cap) {
        cap *= 2;
        keys = (TynelString*)realloc(keys, (size_t)cap * sizeof(TynelString));
        vals = (TynelJsonNode**)realloc(vals, (size_t)cap * sizeof(TynelJsonNode*));
        if (!keys || !vals) tynel_data_error();
      }
      keys[count] = k;
      vals[count] = v;
      count++;
    }
    tynel_jp_skip_ws(p);
    if (p->pos >= p->len) {
      tynel_jp_set_err(p, "unterminated JSON object");
      free(keys);
      free(vals);
      return NULL;
    }
    uint16_t ch = p->units[p->pos];
    if (ch == ',') {
      tynel_jp_adv(p);
    } else if (ch == '}') {
      tynel_jp_adv(p);
      obj->keys = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)count * sizeof(TynelString));
      obj->vals = (TynelJsonNode**)tynel_arena_alloc(&tynel_global_arena, (size_t)count * sizeof(TynelJsonNode*));
      memcpy(obj->keys, keys, (size_t)count * sizeof(TynelString));
      memcpy(obj->vals, vals, (size_t)count * sizeof(TynelJsonNode*));
      obj->entry_count = count;
      free(keys);
      free(vals);
      return obj;
    } else {
      tynel_jp_set_err(p, "expected ',' or '}' in object");
      free(keys);
      free(vals);
      return NULL;
    }
  }
}

static TynelJsonNode* tynel_jp_parse_value(TynelJsonParser* p, int depth) {
  tynel_jp_skip_ws(p);
  if (p->pos >= p->len) {
    tynel_jp_set_err(p, "unexpected EOF expecting JSON value");
    return NULL;
  }
  uint16_t ch = p->units[p->pos];
  switch (ch) {
    case 'n': return tynel_jp_parse_literal(p, "null", 0, 0);
    case 't': return tynel_jp_parse_literal(p, "true", 1, 1);
    case 'f': return tynel_jp_parse_literal(p, "false", 1, 0);
    case '"': {
      TynelString s = { NULL, 0 };
      if (!tynel_jp_parse_string(p, &s)) return NULL;
      TynelJsonNode* n = tynel_json_node_new(3);
      n->str_val = s;
      return n;
    }
    case '[': return tynel_jp_parse_array(p, depth);
    case '{': return tynel_jp_parse_object(p, depth);
    case '-': case '0': case '1': case '2': case '3':
    case '4': case '5': case '6': case '7': case '8': case '9':
      return tynel_jp_parse_number(p);
    default:
      tynel_jp_set_err(p, "unexpected character in JSON");
      return NULL;
  }
}

static uint8_t tynel_json_parse_raw(
    TynelString input,
    TynelJsonNode** out_val,
    TynelString* out_err,
    double* out_off,
    double* out_line,
    double* out_col) {
  TynelJsonParser p;
  memset(&p, 0, sizeof(p));
  p.units = input.data;
  p.len = input.length;
  p.line = 1;
  p.col = 1;

  tynel_jp_skip_ws(&p);
  if (p.pos >= p.len) {
    *out_val = tynel_json_node_new(0);
    *out_err = tynel_ascii_to_string("empty JSON input");
    *out_off = (double)p.pos;
    *out_line = (double)p.line;
    *out_col = (double)p.col;
    return 0;
  }
  TynelJsonNode* v = tynel_jp_parse_value(&p, 0);
  if (!v) {
    *out_val = tynel_json_node_new(0);
    *out_err = p.err_msg;
    *out_off = (double)p.err_off;
    *out_line = (double)p.err_line;
    *out_col = (double)p.err_col;
    return 0;
  }
  tynel_jp_skip_ws(&p);
  if (p.pos < p.len) {
    *out_val = tynel_json_node_new(0);
    *out_err = tynel_ascii_to_string("trailing characters after JSON root");
    *out_off = (double)p.pos;
    *out_line = (double)p.line;
    *out_col = (double)p.col;
    return 0;
  }
  *out_val = v;
  *out_err = (TynelString){ NULL, 0 };
  *out_off = 0.0;
  *out_line = 0.0;
  *out_col = 0.0;
  return 1;
}

static void tynel_jw_write_string(TynelStringBuilder* sb, TynelString s) {
  static const char hex_lo[] = "0123456789abcdef";
  tynel_text_sb_append_char(sb, (double)'"');
  for (int32_t i = 0; i < s.length; i++) {
    uint16_t u = s.data[i];
    switch (u) {
      case '"': tynel_text_sb_append(sb, tynel_ascii_to_string("\\\"")); break;
      case '\\': tynel_text_sb_append(sb, tynel_ascii_to_string("\\\\")); break;
      case '\b': tynel_text_sb_append(sb, tynel_ascii_to_string("\\b")); break;
      case '\f': tynel_text_sb_append(sb, tynel_ascii_to_string("\\f")); break;
      case '\n': tynel_text_sb_append(sb, tynel_ascii_to_string("\\n")); break;
      case '\r': tynel_text_sb_append(sb, tynel_ascii_to_string("\\r")); break;
      case '\t': tynel_text_sb_append(sb, tynel_ascii_to_string("\\t")); break;
      default:
        if (u < 0x20u) {
          char esc[7];
          esc[0] = '\\'; esc[1] = 'u'; esc[2] = '0'; esc[3] = '0';
          esc[4] = hex_lo[(u >> 4) & 0xFu];
          esc[5] = hex_lo[u & 0xFu];
          esc[6] = '\0';
          tynel_text_sb_append(sb, tynel_ascii_to_string(esc));
        } else {
          tynel_text_sb_append_char(sb, (double)u);
        }
        break;
    }
  }
  tynel_text_sb_append_char(sb, (double)'"');
}

static void tynel_jw_indent(TynelStringBuilder* sb, int indent, int depth) {
  int n = indent * depth;
  for (int i = 0; i < n; i++) tynel_text_sb_append_char(sb, (double)' ');
}

static int tynel_jw_write_value(TynelStringBuilder* sb, const TynelJsonNode* v, int indent, int depth, TynelString* out_err) {
  if (!v) {
    tynel_text_sb_append(sb, tynel_ascii_to_string("null"));
    return 1;
  }
  switch (v->kind) {
    case 0:
      tynel_text_sb_append(sb, tynel_ascii_to_string("null"));
      return 1;
    case 1:
      tynel_text_sb_append(sb, tynel_ascii_to_string(v->bool_val ? "true" : "false"));
      return 1;
    case 2:
      if (!isfinite(v->num_val)) {
        *out_err = tynel_ascii_to_string("JSON number cannot be NaN or Infinity");
        return 0;
      }
      if (v->num_val == 0.0) {
        tynel_text_sb_append_char(sb, (double)'0');
        return 1;
      }
      tynel_text_sb_append(sb, tynel_number_to_string(v->num_val));
      return 1;
    case 3:
      tynel_jw_write_string(sb, v->str_val);
      return 1;
    case 4: {
      if (depth + 1 > TYNEL_JSON_MAX_DEPTH) {
        *out_err = tynel_ascii_to_string("JSON nesting depth exceeds 1024");
        return 0;
      }
      if (v->item_count == 0) {
        tynel_text_sb_append(sb, tynel_ascii_to_string("[]"));
        return 1;
      }
      tynel_text_sb_append_char(sb, (double)'[');
      for (int32_t i = 0; i < v->item_count; i++) {
        if (i > 0) tynel_text_sb_append_char(sb, (double)',');
        if (indent > 0) {
          tynel_text_sb_append_char(sb, (double)'\n');
          tynel_jw_indent(sb, indent, depth + 1);
        }
        if (!tynel_jw_write_value(sb, v->items[i], indent, depth + 1, out_err)) return 0;
      }
      if (indent > 0) {
        tynel_text_sb_append_char(sb, (double)'\n');
        tynel_jw_indent(sb, indent, depth);
      }
      tynel_text_sb_append_char(sb, (double)']');
      return 1;
    }
    case 5: {
      if (depth + 1 > TYNEL_JSON_MAX_DEPTH) {
        *out_err = tynel_ascii_to_string("JSON nesting depth exceeds 1024");
        return 0;
      }
      if (v->entry_count == 0) {
        tynel_text_sb_append(sb, tynel_ascii_to_string("{}"));
        return 1;
      }
      int32_t n = v->entry_count;
      int32_t* order = (int32_t*)malloc((size_t)n * sizeof(int32_t));
      if (!order) tynel_data_error();
      for (int32_t i = 0; i < n; i++) order[i] = i;
      for (int32_t i = 1; i < n; i++) {
        int32_t cur = order[i];
        int32_t j = i - 1;
        while (j >= 0 && tynel_cmp_tynel_string_lex(v->keys[order[j]], v->keys[cur]) > 0) {
          order[j + 1] = order[j];
          j--;
        }
        order[j + 1] = cur;
      }
      tynel_text_sb_append_char(sb, (double)'{');
      for (int32_t i = 0; i < n; i++) {
        int32_t idx = order[i];
        if (i > 0) tynel_text_sb_append_char(sb, (double)',');
        if (indent > 0) {
          tynel_text_sb_append_char(sb, (double)'\n');
          tynel_jw_indent(sb, indent, depth + 1);
        }
        tynel_jw_write_string(sb, v->keys[idx]);
        tynel_text_sb_append_char(sb, (double)':');
        if (indent > 0) tynel_text_sb_append_char(sb, (double)' ');
        if (!tynel_jw_write_value(sb, v->vals[idx], indent, depth + 1, out_err)) {
          free(order);
          return 0;
        }
      }
      free(order);
      if (indent > 0) {
        tynel_text_sb_append_char(sb, (double)'\n');
        tynel_jw_indent(sb, indent, depth);
      }
      tynel_text_sb_append_char(sb, (double)'}');
      return 1;
    }
    default:
      tynel_text_sb_append(sb, tynel_ascii_to_string("null"));
      return 1;
  }
}

static uint8_t tynel_json_stringify_raw(
    const TynelJsonNode* v,
    double indent_d,
    TynelString* out_val,
    TynelString* out_err) {
  *out_val = (TynelString){ NULL, 0 };
  *out_err = (TynelString){ NULL, 0 };
  if (!isfinite(indent_d) || trunc(indent_d) != indent_d || indent_d < 0.0 || indent_d > 16.0) {
    *out_err = tynel_ascii_to_string("JSON indent must be integer between 0 and 16");
    return 0;
  }
  TynelStringBuilder* sb = tynel_text_sb_with_capacity(64.0);
  if (!tynel_jw_write_value(sb, v, (int)indent_d, 0, out_err)) {
    return 0;
  }
  *out_val = tynel_text_sb_to_string(sb);
  return 1;
}

#endif /* TYNEL_C99_NATIVES_SYS_H */
