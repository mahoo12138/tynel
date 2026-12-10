#ifndef TYNEL_C99_NET_H
#define TYNEL_C99_NET_H

/* ------------------------------------------------------------------ */
/* @tynel/net (14) Async Socket & HTTP/1.1 C99 Runtime                */
/* Zero external dependencies; ISO C99 + POSIX sockets / Winsock2     */
/* ------------------------------------------------------------------ */

#ifndef _WIN32
#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <netdb.h>
#include <netinet/in.h>
#include <poll.h>
#include <signal.h>
#include <sys/socket.h>
#include <unistd.h>
typedef int TynelSockFd;
#define TYNEL_INVALID_SOCK (-1)
#else
typedef SOCKET TynelSockFd;
#define TYNEL_INVALID_SOCK INVALID_SOCKET
#endif

#define TYNEL_NET_MAX_READ_BYTES (16 * 1024 * 1024)
#define TYNEL_NET_MAX_HTTP_BODY  (64 * 1024 * 1024)
#define TYNEL_NET_DEFAULT_TIMEOUT_MS 30000.0

static int tynel_ascii_tolower(int c) {
  return (c >= 'A' && c <= 'Z') ? (c + ('a' - 'A')) : c;
}

static int tynel_ascii_casecmp(const char* a, const char* b) {
  while (*a && *b) {
    int ca = tynel_ascii_tolower((unsigned char)*a);
    int cb = tynel_ascii_tolower((unsigned char)*b);
    if (ca != cb) return ca - cb;
    a++;
    b++;
  }
  return tynel_ascii_tolower((unsigned char)*a) - tynel_ascii_tolower((unsigned char)*b);
}

static int tynel_ascii_ncasecmp(const char* a, const char* b, size_t n) {
  for (size_t i = 0; i < n; i++) {
    int ca = tynel_ascii_tolower((unsigned char)a[i]);
    int cb = tynel_ascii_tolower((unsigned char)b[i]);
    if (ca != cb || a[i] == '\0') return ca - cb;
  }
  return 0;
}

#ifndef _WIN32
static pthread_once_t tynel_net_sigpipe_once = PTHREAD_ONCE_INIT;
static void tynel_net_ignore_sigpipe_init(void) {
  signal(SIGPIPE, SIG_IGN);
}

static void tynel_net_init_once(void) {
  pthread_once(&tynel_net_sigpipe_once, tynel_net_ignore_sigpipe_init);
}

static void tynel_net_set_nosigpipe(TynelSockFd fd) {
#ifdef SO_NOSIGPIPE
  int one = 1;
  setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &one, sizeof(one));
#else
  (void)fd;
#endif
}

static void tynel_sock_close(TynelSockFd fd) {
  close(fd);
}

static void tynel_sock_shutdown_rw(TynelSockFd fd) {
  shutdown(fd, SHUT_RDWR);
}

static void tynel_sock_shutdown_wr(TynelSockFd fd) {
  shutdown(fd, SHUT_WR);
}

static int tynel_net_last_err(void) {
  return errno;
}

static int tynel_net_is_eintr(int err) {
  return err == EINTR;
}

static int tynel_net_is_inprogress(int err) {
  return err == EINPROGRESS;
}

static void tynel_net_err_str(int err, char* buf, size_t cap) {
  snprintf(buf, cap, "%s", strerror(err));
}

static const char* tynel_net_gai_err_str(int gai) {
  return gai_strerror(gai);
}

static int tynel_net_poll_one(TynelSockFd fd, short events, int timeout_ms) {
  struct pollfd pfd;
  pfd.fd = fd;
  pfd.events = events;
  pfd.revents = 0;
  return poll(&pfd, 1, timeout_ms);
}

static intptr_t tynel_net_send_once(TynelSockFd fd, const void* buf, size_t len) {
#ifdef MSG_NOSIGNAL
  return (intptr_t)send(fd, buf, len, MSG_NOSIGNAL);
#else
  return (intptr_t)send(fd, buf, len, 0);
#endif
}

static intptr_t tynel_net_recv_once(TynelSockFd fd, void* buf, size_t len) {
  return (intptr_t)recv(fd, buf, len, 0);
}
#else
static INIT_ONCE tynel_net_wsa_once = INIT_ONCE_STATIC_INIT;
static BOOL CALLBACK tynel_net_wsa_init_cb(PINIT_ONCE once, PVOID param, PVOID* ctx) {
  (void)once; (void)param; (void)ctx;
  WSADATA wsa;
  WSAStartup(MAKEWORD(2, 2), &wsa);
  return TRUE;
}

static void tynel_net_init_once(void) {
  InitOnceExecuteOnce(&tynel_net_wsa_once, tynel_net_wsa_init_cb, NULL, NULL);
}

static void tynel_net_set_nosigpipe(TynelSockFd fd) {
  (void)fd;
}

static void tynel_sock_close(TynelSockFd fd) {
  closesocket(fd);
}

static void tynel_sock_shutdown_rw(TynelSockFd fd) {
  shutdown(fd, SD_BOTH);
}

static void tynel_sock_shutdown_wr(TynelSockFd fd) {
  shutdown(fd, SD_SEND);
}

static int tynel_net_last_err(void) {
  return (int)WSAGetLastError();
}

static int tynel_net_is_eintr(int err) {
  return err == WSAEINTR;
}

static int tynel_net_is_inprogress(int err) {
  return err == WSAEWOULDBLOCK || err == WSAEINPROGRESS;
}

static void tynel_net_err_str(int err, char* buf, size_t cap) {
  DWORD n = FormatMessageA(
      FORMAT_MESSAGE_FROM_SYSTEM | FORMAT_MESSAGE_IGNORE_INSERTS,
      NULL,
      (DWORD)err,
      MAKELANGID(LANG_NEUTRAL, SUBLANG_DEFAULT),
      buf,
      (DWORD)cap,
      NULL);
  if (n == 0) {
    snprintf(buf, cap, "WSA error %d", err);
    return;
  }
  while (n > 0 && (buf[n - 1] == '\r' || buf[n - 1] == '\n' || buf[n - 1] == ' ')) {
    buf[--n] = '\0';
  }
}

static const char* tynel_net_gai_err_str(int gai) {
  return gai_strerrorA(gai);
}

static int tynel_net_poll_one(TynelSockFd fd, short events, int timeout_ms) {
  WSAPOLLFD pfd;
  pfd.fd = fd;
  pfd.events = events;
  pfd.revents = 0;
  return WSAPoll(&pfd, 1, timeout_ms);
}

static intptr_t tynel_net_send_once(TynelSockFd fd, const void* buf, size_t len) {
  int chunk = len > 2147483647u ? 2147483647 : (int)len;
  int n = send(fd, (const char*)buf, chunk, 0);
  return (n == SOCKET_ERROR) ? (intptr_t)-1 : (intptr_t)n;
}

static intptr_t tynel_net_recv_once(TynelSockFd fd, void* buf, size_t len) {
  int chunk = len > 2147483647u ? 2147483647 : (int)len;
  int n = recv(fd, (char*)buf, chunk, 0);
  return (n == SOCKET_ERROR) ? (intptr_t)-1 : (intptr_t)n;
}
#endif

static int tynel_net_send_all(TynelSockFd fd, const uint8_t* data, size_t len, size_t* out_written) {
  size_t off = 0;
  while (off < len) {
    intptr_t n = tynel_net_send_once(fd, data + off, len - off);
    if (n < 0) {
      if (tynel_net_is_eintr(tynel_net_last_err())) continue;
      if (out_written) *out_written = off;
      return 0;
    }
    if (n == 0) {
      if (out_written) *out_written = off;
      return 0;
    }
    off += (size_t)n;
  }
  if (out_written) *out_written = off;
  return 1;
}

static int tynel_net_parse_host_port(
    const char* addr,
    char* host_out,
    size_t host_cap,
    char* port_out,
    size_t port_cap) {
  if (!addr || !addr[0]) return 0;
  const char* host_start = addr;
  size_t host_len = 0;
  const char* port_start = NULL;
  if (addr[0] == '[') {
    const char* rb = strchr(addr + 1, ']');
    if (!rb || rb[1] != ':') return 0;
    host_start = addr + 1;
    host_len = (size_t)(rb - host_start);
    port_start = rb + 2;
  } else {
    const char* colon = strrchr(addr, ':');
    if (!colon) return 0;
    host_start = addr;
    host_len = (size_t)(colon - addr);
    port_start = colon + 1;
  }
  if (!port_start[0] || host_len + 1u > host_cap || strlen(port_start) + 1u > port_cap) {
    return 0;
  }
  if (host_len > 0) memcpy(host_out, host_start, host_len);
  host_out[host_len] = '\0';
  strcpy(port_out, port_start);
  return 1;
}

static TynelString tynel_net_format_sockaddr(const struct sockaddr* sa) {
  char ip[INET6_ADDRSTRLEN];
  char out[INET6_ADDRSTRLEN + 16];
  if (sa->sa_family == AF_INET) {
    const struct sockaddr_in* in = (const struct sockaddr_in*)sa;
    if (!inet_ntop(AF_INET, (const void*)&in->sin_addr, ip, sizeof(ip))) return (TynelString){ NULL, 0 };
    snprintf(out, sizeof(out), "%s:%u", ip, (unsigned)ntohs(in->sin_port));
    return tynel_ascii_to_string(out);
  }
  if (sa->sa_family == AF_INET6) {
    const struct sockaddr_in6* in6 = (const struct sockaddr_in6*)sa;
    if (!inet_ntop(AF_INET6, (const void*)&in6->sin6_addr, ip, sizeof(ip))) return (TynelString){ NULL, 0 };
    snprintf(out, sizeof(out), "[%s]:%u", ip, (unsigned)ntohs(in6->sin6_port));
    return tynel_ascii_to_string(out);
  }
  return (TynelString){ NULL, 0 };
}

static TynelString tynel_net_fd_local_addr(TynelSockFd fd) {
  struct sockaddr_storage ss;
  socklen_t slen = (socklen_t)sizeof(ss);
  if (getsockname(fd, (struct sockaddr*)&ss, &slen) != 0) return (TynelString){ NULL, 0 };
  return tynel_net_format_sockaddr((const struct sockaddr*)&ss);
}

static TynelString tynel_net_fd_remote_addr(TynelSockFd fd) {
  struct sockaddr_storage ss;
  socklen_t slen = (socklen_t)sizeof(ss);
  if (getpeername(fd, (struct sockaddr*)&ss, &slen) != 0) return (TynelString){ NULL, 0 };
  return tynel_net_format_sockaddr((const struct sockaddr*)&ss);
}

static TynelSockFd tynel_net_dial_tcp_fd(const char* host, const char* port, double timeout_ms, TynelString* out_err) {
  tynel_net_init_once();
  double tms = (isfinite(timeout_ms) && timeout_ms > 0.0) ? timeout_ms : TYNEL_NET_DEFAULT_TIMEOUT_MS;
  struct addrinfo hints;
  memset(&hints, 0, sizeof(hints));
  hints.ai_family = AF_UNSPEC;
  hints.ai_socktype = SOCK_STREAM;
  struct addrinfo* res = NULL;
  int gai = getaddrinfo(host[0] ? host : NULL, port, &hints, &res);
  if (gai != 0) {
    char msg[256];
    snprintf(msg, sizeof(msg), "tcpConnect failed: %s", tynel_net_gai_err_str(gai));
    *out_err = tynel_ascii_to_string(msg);
    return TYNEL_INVALID_SOCK;
  }
#ifndef _WIN32
  int last_err = ECONNREFUSED;
  int timeout_err = ETIMEDOUT;
  int refused_err = ECONNREFUSED;
#else
  int last_err = WSAECONNREFUSED;
  int timeout_err = WSAETIMEDOUT;
  int refused_err = WSAECONNREFUSED;
#endif
  TynelSockFd sock = TYNEL_INVALID_SOCK;
  for (struct addrinfo* p = res; p; p = p->ai_next) {
    TynelSockFd fd = socket(p->ai_family, p->ai_socktype, p->ai_protocol);
    if (fd == TYNEL_INVALID_SOCK) { last_err = tynel_net_last_err(); continue; }
    tynel_net_set_nosigpipe(fd);
#ifndef _WIN32
    int flags = fcntl(fd, F_GETFL, 0);
    if (flags >= 0) fcntl(fd, F_SETFL, flags | O_NONBLOCK);
#else
    u_long nb_on = 1u;
    ioctlsocket(fd, FIONBIO, &nb_on);
#endif
    int rc = connect(fd, p->ai_addr, (int)p->ai_addrlen);
    if (rc == 0) {
#ifndef _WIN32
      if (flags >= 0) fcntl(fd, F_SETFL, flags);
#else
      u_long nb_off = 0u;
      ioctlsocket(fd, FIONBIO, &nb_off);
#endif
      sock = fd;
      break;
    }
    int cerr = tynel_net_last_err();
    if (tynel_net_is_inprogress(cerr)) {
      int wait_i = tms > 2147483647.0 ? 2147483647 : (int)ceil(tms);
      int pr = tynel_net_poll_one(fd, POLLOUT, wait_i);
      if (pr > 0) {
        int so_err = 0;
        socklen_t elen = (socklen_t)sizeof(so_err);
        if (getsockopt(fd, SOL_SOCKET, SO_ERROR, (char*)&so_err, &elen) == 0 && so_err == 0) {
#ifndef _WIN32
          if (flags >= 0) fcntl(fd, F_SETFL, flags);
#else
          u_long nb_off = 0u;
          ioctlsocket(fd, FIONBIO, &nb_off);
#endif
          sock = fd;
          break;
        }
        last_err = so_err ? so_err : refused_err;
      } else if (pr == 0) {
        last_err = timeout_err;
      } else {
        last_err = tynel_net_last_err();
      }
    } else {
      last_err = cerr;
    }
    tynel_sock_close(fd);
  }
  freeaddrinfo(res);
  if (sock == TYNEL_INVALID_SOCK) {
    char ebuf[192], msg[256];
    tynel_net_err_str(last_err, ebuf, sizeof(ebuf));
    snprintf(msg, sizeof(msg), "tcpConnect failed: %s", ebuf);
    *out_err = tynel_ascii_to_string(msg);
  }
  return sock;
}

static TynelSockFd tynel_net_listen_tcp_fd(const char* addr, TynelString* out_bound, TynelString* out_err) {
  tynel_net_init_once();
  char host[256], port[32];
  if (!tynel_net_parse_host_port(addr, host, sizeof(host), port, sizeof(port))) {
    *out_err = tynel_ascii_to_string("tcpListen failed: invalid address");
    return TYNEL_INVALID_SOCK;
  }
  struct addrinfo hints;
  memset(&hints, 0, sizeof(hints));
  hints.ai_family = (host[0] == '\0') ? AF_INET : AF_UNSPEC;
  hints.ai_socktype = SOCK_STREAM;
  hints.ai_flags = AI_PASSIVE;
  struct addrinfo* res = NULL;
  int gai = getaddrinfo(host[0] ? host : NULL, port, &hints, &res);
  if (gai != 0) {
    char msg[256];
    snprintf(msg, sizeof(msg), "tcpListen failed: %s", tynel_net_gai_err_str(gai));
    *out_err = tynel_ascii_to_string(msg);
    return TYNEL_INVALID_SOCK;
  }
  TynelSockFd fd = TYNEL_INVALID_SOCK;
#ifndef _WIN32
  int last_err = EADDRINUSE;
#else
  int last_err = WSAEADDRINUSE;
#endif
  for (struct addrinfo* p = res; p; p = p->ai_next) {
    TynelSockFd s = socket(p->ai_family, p->ai_socktype, p->ai_protocol);
    if (s == TYNEL_INVALID_SOCK) { last_err = tynel_net_last_err(); continue; }
    int one = 1;
    setsockopt(s, SOL_SOCKET, SO_REUSEADDR, (const char*)&one, sizeof(one));
    tynel_net_set_nosigpipe(s);
    if (bind(s, p->ai_addr, (int)p->ai_addrlen) == 0 && listen(s, 128) == 0) {
      fd = s;
      break;
    }
    last_err = tynel_net_last_err();
    tynel_sock_close(s);
  }
  freeaddrinfo(res);
  if (fd == TYNEL_INVALID_SOCK) {
    char ebuf[192], msg[256];
    tynel_net_err_str(last_err, ebuf, sizeof(ebuf));
    snprintf(msg, sizeof(msg), "tcpListen failed: %s", ebuf);
    *out_err = tynel_ascii_to_string(msg);
    return TYNEL_INVALID_SOCK;
  }
  *out_bound = tynel_net_fd_local_addr(fd);
  return fd;
}

/* ================================================================== */
/* Registries: TcpListener, TcpConn, HttpServer                       */
/* ================================================================== */

typedef struct TynelTcpListenerImpl {
  TynelOsMutex mu;
  TynelSockFd fd;
  uint8_t closed;
} TynelTcpListenerImpl;

typedef struct TynelTcpConnImpl {
  TynelOsMutex mu;
  TynelSockFd fd;
  uint8_t closed;
} TynelTcpConnImpl;

typedef void (*TynelHttpHandlerInvoke)(
    TynelClosure fn,
    TynelString method,
    TynelString path,
    TynelString raw_query,
    const TynelString* req_h_names,
    const TynelString* req_h_vals,
    int32_t req_h_count,
    TynelString req_body,
    double* out_status,
    TynelString** out_h_names,
    TynelString** out_h_vals,
    int32_t* out_h_count,
    TynelString* out_body);

typedef struct TynelHttpServerImpl {
  TynelOsMutex mu;
  TynelSockFd fd;
  uint8_t closed;
  TynelClosure handler;
  TynelHttpHandlerInvoke invoke;
} TynelHttpServerImpl;

TYNEL_REG_DECL(tcpln, TynelTcpListenerImpl)
TYNEL_REG_DECL(tcpconn, TynelTcpConnImpl)
TYNEL_REG_DECL(httpsrv, TynelHttpServerImpl)

/* Maker callbacks supplied by generated C99 code */
typedef void* (*TynelNetStatusMaker)(uint8_t ok, TynelString err);
typedef void* (*TynelNetDnsMaker)(uint8_t ok, TynelSlice addrs, TynelString err);
typedef void* (*TynelNetListenerMaker)(uint8_t ok, double id, TynelString addr, TynelString err);
typedef void* (*TynelNetConnMaker)(uint8_t ok, double id, TynelString local_addr, TynelString remote_addr, TynelString err);
typedef void* (*TynelNetReadMaker)(uint8_t ok, TynelBytes* data, uint8_t eof, TynelString err);
typedef void* (*TynelNetWriteMaker)(uint8_t ok, double written, TynelString err);
typedef void* (*TynelNetHttpRespMaker)(
    uint8_t ok,
    double status,
    TynelString status_text,
    const TynelString* h_names,
    const TynelString* h_vals,
    int32_t h_count,
    TynelString body,
    TynelString err);
typedef void* (*TynelNetHttpServerMaker)(uint8_t ok, double id, TynelString addr, TynelString err);

/* ================================================================== */
/* 1. dnsLookup                                                       */
/* ================================================================== */

typedef struct TynelDnsArgs {
  TynelPromise* out;
  TynelString host;
  TynelNetDnsMaker maker;
} TynelDnsArgs;

static void* tynel_net_dns_worker(void* raw) {
  TynelDnsArgs* a = (TynelDnsArgs*)raw;
  TynelPromise* out = a->out;
  TynelString host = a->host;
  TynelNetDnsMaker maker = a->maker;
  free(a);

  if (host.length == 0) {
    tynel_promise_settle_resolve(out, maker(0, (TynelSlice){ NULL, 0, 0 }, tynel_ascii_to_string("dnsLookup: host must not be empty")));
    return NULL;
  }
  tynel_net_init_once();
  size_t hlen = 0;
  char* host_c = (char*)tynel_string_to_utf8_cstr(host, &hlen);
  struct addrinfo hints;
  memset(&hints, 0, sizeof(hints));
  hints.ai_family = AF_UNSPEC;
  hints.ai_socktype = SOCK_STREAM;
  struct addrinfo* res = NULL;
  int gai = getaddrinfo(host_c, NULL, &hints, &res);
  if (gai != 0) {
    char msg[256];
    snprintf(msg, sizeof(msg), "dnsLookup failed: %s", tynel_net_gai_err_str(gai));
    tynel_promise_settle_resolve(out, maker(0, (TynelSlice){ NULL, 0, 0 }, tynel_ascii_to_string(msg)));
    return NULL;
  }
  int32_t cap = 8, count = 0;
  TynelString* addrs = (TynelString*)malloc((size_t)cap * sizeof(TynelString));
  if (!addrs) tynel_data_error();
  for (struct addrinfo* p = res; p; p = p->ai_next) {
    char ip[INET6_ADDRSTRLEN];
    const void* src = NULL;
    if (p->ai_family == AF_INET) src = &((struct sockaddr_in*)p->ai_addr)->sin_addr;
    else if (p->ai_family == AF_INET6) src = &((struct sockaddr_in6*)p->ai_addr)->sin6_addr;
    if (!src || !inet_ntop(p->ai_family, src, ip, sizeof(ip))) continue;
    TynelString s = tynel_ascii_to_string(ip);
    int dup = 0;
    for (int32_t i = 0; i < count; i++) {
      if (tynel_str_eq(addrs[i], s)) { dup = 1; break; }
    }
    if (dup) continue;
    if (count >= cap) {
      cap *= 2;
      addrs = (TynelString*)realloc(addrs, (size_t)cap * sizeof(TynelString));
      if (!addrs) tynel_data_error();
    }
    addrs[count++] = s;
  }
  freeaddrinfo(res);
  TynelSlice sl = { NULL, count, count };
  if (count > 0) {
    TynelString* arr = (TynelString*)tynel_alloc((size_t)count * sizeof(TynelString), 0);
    memcpy(arr, addrs, (size_t)count * sizeof(TynelString));
    sl.data = arr;
  }
  free(addrs);
  tynel_promise_settle_resolve(out, maker(1, sl, (TynelString){ NULL, 0 }));
  return NULL;
}

static TynelPromise* tynel_net_dns_lookup_raw(uint32_t prom_type, TynelString host, TynelNetDnsMaker maker) {
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  TynelDnsArgs* a = (TynelDnsArgs*)malloc(sizeof(TynelDnsArgs));
  if (!a) tynel_data_error();
  a->out = out;
  a->host = host;
  a->maker = maker;
  tynel_spawn_worker(tynel_net_dns_worker, a);
  return out;
}

/* ================================================================== */
/* 2-9. TCP & TLS                                                     */
/* ================================================================== */

static TynelPromise* tynel_net_tcp_listen_raw(uint32_t prom_type, TynelString addr, TynelNetListenerMaker maker) {
  size_t alen = 0;
  char* addr_c = (char*)tynel_string_to_utf8_cstr(addr, &alen);
  TynelString bound = { NULL, 0 };
  TynelString err = { NULL, 0 };
  TynelSockFd fd = tynel_net_listen_tcp_fd(addr_c, &bound, &err);
  if (fd == TYNEL_INVALID_SOCK) {
    return tynel_promise_resolved(prom_type, maker(0, 0.0, (TynelString){ NULL, 0 }, err));
  }
  TynelTcpListenerImpl* ln = (TynelTcpListenerImpl*)calloc(1, sizeof(TynelTcpListenerImpl));
  if (!ln) tynel_data_error();
  tynel_os_mutex_init(&ln->mu);
  ln->fd = fd;
  double id = (double)tynel_reg_tcpln_add(ln);
  return tynel_promise_resolved(prom_type, maker(1, id, bound, (TynelString){ NULL, 0 }));
}

typedef struct TynelTcpAcceptArgs {
  TynelPromise* out;
  double ln_id;
  TynelNetConnMaker maker;
} TynelTcpAcceptArgs;

static void* tynel_net_tcp_accept_worker(void* raw) {
  TynelTcpAcceptArgs* a = (TynelTcpAcceptArgs*)raw;
  TynelPromise* out = a->out;
  double ln_id = a->ln_id;
  TynelNetConnMaker maker = a->maker;
  free(a);
  TynelTcpListenerImpl* ln = tynel_reg_tcpln_get(ln_id);
  if (!ln) {
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, (TynelString){ NULL, 0 }, tynel_ascii_to_string("tcpAccept: invalid listener handle")));
    return NULL;
  }
  tynel_os_mutex_lock(&ln->mu);
  TynelSockFd lfd = ln->closed ? TYNEL_INVALID_SOCK : ln->fd;
  tynel_os_mutex_unlock(&ln->mu);
  if (lfd == TYNEL_INVALID_SOCK) {
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, (TynelString){ NULL, 0 }, tynel_ascii_to_string("tcpAccept: listener is closed")));
    return NULL;
  }
  struct sockaddr_storage ss;
  socklen_t slen = (socklen_t)sizeof(ss);
  TynelSockFd cfd = accept(lfd, (struct sockaddr*)&ss, &slen);
  if (cfd == TYNEL_INVALID_SOCK) {
    char ebuf[192], msg[256];
    tynel_net_err_str(tynel_net_last_err(), ebuf, sizeof(ebuf));
    snprintf(msg, sizeof(msg), "tcpAccept failed: %s", ebuf);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, (TynelString){ NULL, 0 }, tynel_ascii_to_string(msg)));
    return NULL;
  }
  tynel_net_set_nosigpipe(cfd);
  TynelTcpConnImpl* conn = (TynelTcpConnImpl*)calloc(1, sizeof(TynelTcpConnImpl));
  if (!conn) tynel_data_error();
  tynel_os_mutex_init(&conn->mu);
  conn->fd = cfd;
  double cid = (double)tynel_reg_tcpconn_add(conn);
  TynelString la = tynel_net_fd_local_addr(cfd);
  TynelString ra = tynel_net_fd_remote_addr(cfd);
  tynel_promise_settle_resolve(out, maker(1, cid, la, ra, (TynelString){ NULL, 0 }));
  return NULL;
}

static TynelPromise* tynel_net_tcp_accept_raw(uint32_t prom_type, double ln_id, TynelNetConnMaker maker) {
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  TynelTcpAcceptArgs* a = (TynelTcpAcceptArgs*)malloc(sizeof(TynelTcpAcceptArgs));
  if (!a) tynel_data_error();
  a->out = out;
  a->ln_id = ln_id;
  a->maker = maker;
  tynel_spawn_worker(tynel_net_tcp_accept_worker, a);
  return out;
}

static TynelPromise* tynel_net_tcp_listener_close_raw(uint32_t prom_type, double ln_id, TynelNetStatusMaker maker) {
  TynelTcpListenerImpl* ln = tynel_reg_tcpln_get(ln_id);
  if (!ln) {
    return tynel_promise_resolved(prom_type, maker(0, tynel_ascii_to_string("tcpListenerClose: invalid listener handle")));
  }
  tynel_os_mutex_lock(&ln->mu);
  TynelSockFd fd = ln->closed ? TYNEL_INVALID_SOCK : ln->fd;
  ln->closed = 1;
  ln->fd = TYNEL_INVALID_SOCK;
  tynel_os_mutex_unlock(&ln->mu);
  if (fd != TYNEL_INVALID_SOCK) {
    tynel_sock_shutdown_rw(fd);
    tynel_sock_close(fd);
  }
  return tynel_promise_resolved(prom_type, maker(1, (TynelString){ NULL, 0 }));
}

typedef struct TynelTcpConnectArgs {
  TynelPromise* out;
  TynelString addr;
  double timeout_ms;
  TynelNetConnMaker maker;
} TynelTcpConnectArgs;

static void* tynel_net_tcp_connect_worker(void* raw) {
  TynelTcpConnectArgs* a = (TynelTcpConnectArgs*)raw;
  TynelPromise* out = a->out;
  TynelString addr = a->addr;
  double tms = a->timeout_ms;
  TynelNetConnMaker maker = a->maker;
  free(a);
  size_t alen = 0;
  char* addr_c = (char*)tynel_string_to_utf8_cstr(addr, &alen);
  char host[256], port[32];
  if (!tynel_net_parse_host_port(addr_c, host, sizeof(host), port, sizeof(port))) {
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, (TynelString){ NULL, 0 }, tynel_ascii_to_string("tcpConnect failed: invalid address")));
    return NULL;
  }
  TynelString err = { NULL, 0 };
  TynelSockFd fd = tynel_net_dial_tcp_fd(host, port, tms, &err);
  if (fd == TYNEL_INVALID_SOCK) {
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, (TynelString){ NULL, 0 }, err));
    return NULL;
  }
  TynelTcpConnImpl* conn = (TynelTcpConnImpl*)calloc(1, sizeof(TynelTcpConnImpl));
  if (!conn) tynel_data_error();
  tynel_os_mutex_init(&conn->mu);
  conn->fd = fd;
  double cid = (double)tynel_reg_tcpconn_add(conn);
  TynelString la = tynel_net_fd_local_addr(fd);
  TynelString ra = tynel_net_fd_remote_addr(fd);
  tynel_promise_settle_resolve(out, maker(1, cid, la, ra, (TynelString){ NULL, 0 }));
  return NULL;
}

static TynelPromise* tynel_net_tcp_connect_raw(uint32_t prom_type, TynelString addr, double timeout_ms, TynelNetConnMaker maker) {
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  TynelTcpConnectArgs* a = (TynelTcpConnectArgs*)malloc(sizeof(TynelTcpConnectArgs));
  if (!a) tynel_data_error();
  a->out = out;
  a->addr = addr;
  a->timeout_ms = timeout_ms;
  a->maker = maker;
  tynel_spawn_worker(tynel_net_tcp_connect_worker, a);
  return out;
}

static TynelPromise* tynel_net_tls_connect_raw(
    uint32_t prom_type,
    TynelString addr,
    TynelString server_name,
    uint8_t insecure_skip_verify,
    double timeout_ms,
    TynelNetConnMaker maker) {
  (void)addr; (void)server_name; (void)insecure_skip_verify; (void)timeout_ms;
  return tynel_promise_resolved(
      prom_type,
      maker(0, 0.0, (TynelString){ NULL, 0 }, (TynelString){ NULL, 0 },
            tynel_ascii_to_string("tlsConnect failed: TLS is not linked in zero-dependency C99 runtime")));
}

typedef struct TynelTcpReadArgs {
  TynelPromise* out;
  double conn_id;
  double max_bytes;
  TynelNetReadMaker maker;
} TynelTcpReadArgs;

static void* tynel_net_tcp_read_worker(void* raw) {
  TynelTcpReadArgs* a = (TynelTcpReadArgs*)raw;
  TynelPromise* out = a->out;
  double conn_id = a->conn_id;
  double max_b = a->max_bytes;
  TynelNetReadMaker maker = a->maker;
  free(a);

  if (!isfinite(max_b) || max_b < 1.0 || trunc(max_b) != max_b) {
    tynel_promise_settle_resolve(out, maker(0, tynel_bytes_bytes_new(0.0), 0, tynel_ascii_to_string("tcpRead: maxBytes must be a positive integer")));
    return NULL;
  }
  size_t n = max_b > (double)TYNEL_NET_MAX_READ_BYTES ? (size_t)TYNEL_NET_MAX_READ_BYTES : (size_t)max_b;
  TynelTcpConnImpl* conn = tynel_reg_tcpconn_get(conn_id);
  if (!conn) {
    tynel_promise_settle_resolve(out, maker(0, tynel_bytes_bytes_new(0.0), 0, tynel_ascii_to_string("tcpRead: invalid connection handle")));
    return NULL;
  }
  tynel_os_mutex_lock(&conn->mu);
  TynelSockFd fd = conn->closed ? TYNEL_INVALID_SOCK : conn->fd;
  tynel_os_mutex_unlock(&conn->mu);
  if (fd == TYNEL_INVALID_SOCK) {
    tynel_promise_settle_resolve(out, maker(0, tynel_bytes_bytes_new(0.0), 0, tynel_ascii_to_string("tcpRead: connection is closed")));
    return NULL;
  }
  uint8_t* tmp = (uint8_t*)malloc(n);
  if (!tmp) tynel_data_error();
  intptr_t r = -1;
  int rerr = 0;
  do {
    r = tynel_net_recv_once(fd, tmp, n);
    rerr = (r < 0) ? tynel_net_last_err() : 0;
  } while (r < 0 && tynel_net_is_eintr(rerr));
  if (r > 0) {
    TynelBytes* b = tynel_bytes_bytes_new((double)r);
    if (b->data) memcpy(b->data, tmp, (size_t)r);
    free(tmp);
    tynel_promise_settle_resolve(out, maker(1, b, 0, (TynelString){ NULL, 0 }));
    return NULL;
  }
  free(tmp);
  if (r == 0) {
    tynel_promise_settle_resolve(out, maker(1, tynel_bytes_bytes_new(0.0), 1, (TynelString){ NULL, 0 }));
    return NULL;
  }
  char ebuf[192], msg[256];
  tynel_net_err_str(rerr, ebuf, sizeof(ebuf));
  snprintf(msg, sizeof(msg), "tcpRead failed: %s", ebuf);
  tynel_promise_settle_resolve(out, maker(0, tynel_bytes_bytes_new(0.0), 0, tynel_ascii_to_string(msg)));
  return NULL;
}

static TynelPromise* tynel_net_tcp_read_raw(uint32_t prom_type, double conn_id, double max_bytes, TynelNetReadMaker maker) {
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  TynelTcpReadArgs* a = (TynelTcpReadArgs*)malloc(sizeof(TynelTcpReadArgs));
  if (!a) tynel_data_error();
  a->out = out;
  a->conn_id = conn_id;
  a->max_bytes = max_bytes;
  a->maker = maker;
  tynel_spawn_worker(tynel_net_tcp_read_worker, a);
  return out;
}

typedef struct TynelTcpWriteArgs {
  TynelPromise* out;
  double conn_id;
  uint8_t* data_copy;
  size_t len;
  TynelNetWriteMaker maker;
} TynelTcpWriteArgs;

static void* tynel_net_tcp_write_worker(void* raw) {
  TynelTcpWriteArgs* a = (TynelTcpWriteArgs*)raw;
  TynelPromise* out = a->out;
  double conn_id = a->conn_id;
  uint8_t* data = a->data_copy;
  size_t len = a->len;
  TynelNetWriteMaker maker = a->maker;
  free(a);

  TynelTcpConnImpl* conn = tynel_reg_tcpconn_get(conn_id);
  if (!conn) {
    free(data);
    tynel_promise_settle_resolve(out, maker(0, 0.0, tynel_ascii_to_string("tcpWrite: invalid connection handle")));
    return NULL;
  }
  tynel_os_mutex_lock(&conn->mu);
  TynelSockFd fd = conn->closed ? TYNEL_INVALID_SOCK : conn->fd;
  tynel_os_mutex_unlock(&conn->mu);
  if (fd == TYNEL_INVALID_SOCK) {
    free(data);
    tynel_promise_settle_resolve(out, maker(0, 0.0, tynel_ascii_to_string("tcpWrite: connection is closed")));
    return NULL;
  }
  size_t written = 0;
  int ok = tynel_net_send_all(fd, data, len, &written);
  int err_no = tynel_net_last_err();
  free(data);
  if (!ok) {
    char ebuf[192], msg[256];
    tynel_net_err_str(err_no, ebuf, sizeof(ebuf));
    snprintf(msg, sizeof(msg), "tcpWrite failed: %s", ebuf);
    tynel_promise_settle_resolve(out, maker(0, (double)written, tynel_ascii_to_string(msg)));
    return NULL;
  }
  tynel_promise_settle_resolve(out, maker(1, (double)written, (TynelString){ NULL, 0 }));
  return NULL;
}

static TynelPromise* tynel_net_tcp_write_raw(uint32_t prom_type, double conn_id, TynelBytes* data, TynelNetWriteMaker maker) {
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  size_t len = (data && data->length > 0) ? (size_t)data->length : 0u;
  uint8_t* copy = NULL;
  if (len > 0) {
    copy = (uint8_t*)malloc(len);
    if (!copy) tynel_data_error();
    memcpy(copy, data->data, len);
  }
  TynelTcpWriteArgs* a = (TynelTcpWriteArgs*)malloc(sizeof(TynelTcpWriteArgs));
  if (!a) tynel_data_error();
  a->out = out;
  a->conn_id = conn_id;
  a->data_copy = copy;
  a->len = len;
  a->maker = maker;
  tynel_spawn_worker(tynel_net_tcp_write_worker, a);
  return out;
}

static TynelPromise* tynel_net_tcp_close_raw(uint32_t prom_type, double conn_id, TynelNetStatusMaker maker) {
  TynelTcpConnImpl* conn = tynel_reg_tcpconn_get(conn_id);
  if (!conn) {
    return tynel_promise_resolved(prom_type, maker(0, tynel_ascii_to_string("tcpClose: invalid connection handle")));
  }
  tynel_os_mutex_lock(&conn->mu);
  TynelSockFd fd = conn->closed ? TYNEL_INVALID_SOCK : conn->fd;
  conn->closed = 1;
  conn->fd = TYNEL_INVALID_SOCK;
  tynel_os_mutex_unlock(&conn->mu);
  if (fd != TYNEL_INVALID_SOCK) {
    tynel_sock_shutdown_rw(fd);
    tynel_sock_close(fd);
  }
  return tynel_promise_resolved(prom_type, maker(1, (TynelString){ NULL, 0 }));
}

/* ================================================================== */
/* 10-14. HTTP/1.1 Client & Server                                    */
/* ================================================================== */

typedef struct TynelByteBuf {
  uint8_t* data;
  size_t len;
  size_t cap;
} TynelByteBuf;

static void tynel_bb_append(TynelByteBuf* b, const void* src, size_t n) {
  if (n == 0) return;
  if (b->len + n + 1u > b->cap) {
    size_t nc = b->cap > 0 ? b->cap * 2u : 512u;
    while (nc < b->len + n + 1u) nc *= 2u;
    uint8_t* nd = (uint8_t*)realloc(b->data, nc);
    if (!nd) tynel_data_error();
    b->data = nd;
    b->cap = nc;
  }
  memcpy(b->data + b->len, src, n);
  b->len += n;
  b->data[b->len] = '\0';
}

static void tynel_bb_append_cstr(TynelByteBuf* b, const char* s) {
  tynel_bb_append(b, s, strlen(s));
}

static const char* tynel_http_reason_phrase(int status) {
  switch (status) {
    case 200: return "OK";
    case 201: return "Created";
    case 202: return "Accepted";
    case 204: return "No Content";
    case 301: return "Moved Permanently";
    case 302: return "Found";
    case 304: return "Not Modified";
    case 400: return "Bad Request";
    case 401: return "Unauthorized";
    case 403: return "Forbidden";
    case 404: return "Not Found";
    case 405: return "Method Not Allowed";
    case 413: return "Payload Too Large";
    case 500: return "Internal Server Error";
    case 502: return "Bad Gateway";
    case 503: return "Service Unavailable";
    default: return "OK";
  }
}

static int tynel_http_parse_url(
    const char* url,
    char* host_out, size_t host_cap,
    char* port_out, size_t port_cap,
    char* target_out, size_t target_cap,
    int* is_https) {
  *is_https = 0;
  const char* p = NULL;
  if (tynel_ascii_ncasecmp(url, "http://", 7) == 0) {
    p = url + 7;
    strcpy(port_out, "80");
  } else if (tynel_ascii_ncasecmp(url, "https://", 8) == 0) {
    *is_https = 1;
    p = url + 8;
    strcpy(port_out, "443");
  } else {
    return 0;
  }
  const char* path_start = p;
  while (*path_start && *path_start != '/' && *path_start != '?') path_start++;
  size_t auth_len = (size_t)(path_start - p);
  if (auth_len == 0) return 0;

  if (p[0] == '[') {
    const char* rb = (const char*)memchr(p + 1, ']', auth_len - 1u);
    if (!rb) return 0;
    size_t hlen = (size_t)(rb - (p + 1));
    if (hlen + 1u > host_cap) return 0;
    memcpy(host_out, p + 1, hlen);
    host_out[hlen] = '\0';
    if (rb + 1 < path_start && rb[1] == ':') {
      size_t plen = (size_t)(path_start - (rb + 2));
      if (plen == 0 || plen + 1u > port_cap) return 0;
      memcpy(port_out, rb + 2, plen);
      port_out[plen] = '\0';
    }
  } else {
    const char* colon = (const char*)memchr(p, ':', auth_len);
    if (colon) {
      size_t hlen = (size_t)(colon - p);
      size_t plen = (size_t)(path_start - (colon + 1));
      if (hlen == 0 || plen == 0 || hlen + 1u > host_cap || plen + 1u > port_cap) return 0;
      memcpy(host_out, p, hlen);
      host_out[hlen] = '\0';
      memcpy(port_out, colon + 1, plen);
      port_out[plen] = '\0';
    } else {
      if (auth_len + 1u > host_cap) return 0;
      memcpy(host_out, p, auth_len);
      host_out[auth_len] = '\0';
    }
  }
  if (*path_start == '\0') {
    strcpy(target_out, "/");
  } else if (*path_start == '?') {
    if (strlen(path_start) + 2u > target_cap) return 0;
    target_out[0] = '/';
    strcpy(target_out + 1, path_start);
  } else {
    if (strlen(path_start) + 1u > target_cap) return 0;
    strcpy(target_out, path_start);
  }
  return 1;
}

static int tynel_http_decode_chunked(const uint8_t* src, size_t src_len, TynelByteBuf* out) {
  size_t pos = 0;
  while (pos < src_len) {
    const uint8_t* crlf = NULL;
    for (size_t i = pos; i + 1u < src_len; i++) {
      if (src[i] == '\r' && src[i + 1u] == '\n') { crlf = src + i; break; }
    }
    if (!crlf) return 0;
    size_t chunk_sz = 0;
    for (size_t i = pos; src + i < crlf; i++) {
      uint8_t c = src[i];
      if (c == ';') break;
      int d = -1;
      if (c >= '0' && c <= '9') d = c - '0';
      else if (c >= 'a' && c <= 'f') d = 10 + (c - 'a');
      else if (c >= 'A' && c <= 'F') d = 10 + (c - 'A');
      else if (c == ' ' || c == '\t') continue;
      else return 0;
      chunk_sz = (chunk_sz << 4) | (size_t)d;
    }
    pos = (size_t)(crlf - src) + 2u;
    if (chunk_sz == 0) return 1;
    if (pos + chunk_sz + 2u > src_len) return 0;
    if (out->len + chunk_sz > TYNEL_NET_MAX_HTTP_BODY) return 0;
    tynel_bb_append(out, src + pos, chunk_sz);
    pos += chunk_sz + 2u;
  }
  return 1;
}

static void tynel_http_sort_headers(TynelString* names, TynelString* vals, int32_t n) {
  for (int32_t i = 1; i < n; i++) {
    TynelString kn = names[i];
    TynelString kv = vals[i];
    int32_t j = i - 1;
    while (j >= 0 && tynel_cmp_tynel_string_lex(names[j], kn) > 0) {
      names[j + 1] = names[j];
      vals[j + 1] = vals[j];
      j--;
    }
    names[j + 1] = kn;
    vals[j + 1] = kv;
  }
}

typedef struct TynelHttpFetchArgs {
  TynelPromise* out;
  TynelString method;
  TynelString url;
  TynelString* h_names;
  TynelString* h_vals;
  int32_t h_count;
  TynelString body;
  double timeout_ms;
  TynelNetHttpRespMaker maker;
} TynelHttpFetchArgs;

static void* tynel_net_http_fetch_worker(void* raw) {
  TynelHttpFetchArgs* a = (TynelHttpFetchArgs*)raw;
  TynelPromise* out = a->out;
  TynelString method = a->method;
  TynelString url = a->url;
  TynelString* h_names = a->h_names;
  TynelString* h_vals = a->h_vals;
  int32_t h_count = a->h_count;
  TynelString body = a->body;
  double tms = a->timeout_ms;
  TynelNetHttpRespMaker maker = a->maker;
  free(a);

  if (url.length == 0) {
    free(h_names); free(h_vals);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string("httpFetch: url must not be empty")));
    return NULL;
  }
  size_t ulen = 0;
  char* url_c = (char*)tynel_string_to_utf8_cstr(url, &ulen);
  char host[256], port[32], target[4096];
  int is_https = 0;
  if (!tynel_http_parse_url(url_c, host, sizeof(host), port, sizeof(port), target, sizeof(target), &is_https)) {
    free(h_names); free(h_vals);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string("httpFetch request error: invalid URL")));
    return NULL;
  }
  if (is_https) {
    free(h_names); free(h_vals);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string("httpFetch failed: HTTPS/TLS is not linked in zero-dependency C99 runtime")));
    return NULL;
  }
  TynelString dial_err = { NULL, 0 };
  TynelSockFd fd = tynel_net_dial_tcp_fd(host, port, tms, &dial_err);
  if (fd == TYNEL_INVALID_SOCK) {
    free(h_names); free(h_vals);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, dial_err));
    return NULL;
  }
  /* Build HTTP/1.1 request */
  TynelByteBuf req = { NULL, 0, 0 };
  if (method.length == 0) {
    tynel_bb_append_cstr(&req, "GET");
  } else {
    size_t mlen = 0;
    uint8_t* mu = tynel_string_to_utf8_cstr(method, &mlen);
    tynel_bb_append(&req, mu, mlen);
  }
  tynel_bb_append_cstr(&req, " ");
  tynel_bb_append_cstr(&req, target);
  tynel_bb_append_cstr(&req, " HTTP/1.1\r\nHost: ");
  tynel_bb_append_cstr(&req, host);
  if (strcmp(port, "80") != 0) {
    tynel_bb_append_cstr(&req, ":");
    tynel_bb_append_cstr(&req, port);
  }
  tynel_bb_append_cstr(&req, "\r\nConnection: close\r\n");

  size_t body_len = 0;
  uint8_t* body_u8 = NULL;
  if (body.length > 0) {
    body_u8 = tynel_string_to_utf8_cstr(body, &body_len);
  }
  int has_cl = 0;
  for (int32_t i = 0; i < h_count; i++) {
    if (h_names[i].length == 0) continue;
    size_t nlen = 0, vlen = 0;
    char* nc = (char*)tynel_string_to_utf8_cstr(h_names[i], &nlen);
    char* vc = (char*)tynel_string_to_utf8_cstr(h_vals[i], &vlen);
    if (tynel_ascii_casecmp(nc, "Content-Length") == 0) has_cl = 1;
    tynel_bb_append(&req, nc, nlen);
    tynel_bb_append_cstr(&req, ": ");
    tynel_bb_append(&req, vc, vlen);
    tynel_bb_append_cstr(&req, "\r\n");
  }
  free(h_names);
  free(h_vals);
  if (body_len > 0 && !has_cl) {
    char clbuf[64];
    snprintf(clbuf, sizeof(clbuf), "Content-Length: %lu\r\n", (unsigned long)body_len);
    tynel_bb_append_cstr(&req, clbuf);
  }
  tynel_bb_append_cstr(&req, "\r\n");
  if (body_len > 0) {
    tynel_bb_append(&req, body_u8, body_len);
  }
  if (!tynel_net_send_all(fd, req.data, req.len, NULL)) {
    free(req.data);
    tynel_sock_close(fd);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string("httpFetch failed: write error")));
    return NULL;
  }
  free(req.data);

  /* Read full HTTP response until EOF */
  TynelByteBuf resp = { NULL, 0, 0 };
  double wait_ms = (isfinite(tms) && tms > 0.0) ? tms : TYNEL_NET_DEFAULT_TIMEOUT_MS;
  double start_ms = tynel_time_monotonic_ns() / 1e6;
  uint8_t chunk[8192];
  int read_err = 0;
  for (;;) {
    double rem = wait_ms - ((tynel_time_monotonic_ns() / 1e6) - start_ms);
    if (rem <= 0.0) { read_err = 2; break; }
    int pr = tynel_net_poll_one(fd, POLLIN, rem > 2147483647.0 ? 2147483647 : (int)ceil(rem));
    if (pr < 0) {
      if (tynel_net_is_eintr(tynel_net_last_err())) continue;
      read_err = 1;
      break;
    }
    if (pr == 0) { read_err = 2; break; }
    intptr_t nr = tynel_net_recv_once(fd, chunk, sizeof(chunk));
    if (nr < 0) {
      if (tynel_net_is_eintr(tynel_net_last_err())) continue;
      read_err = 1;
      break;
    }
    if (nr == 0) break;
    if (resp.len + (size_t)nr > (size_t)TYNEL_NET_MAX_HTTP_BODY + 1048576u) {
      read_err = 3;
      break;
    }
    tynel_bb_append(&resp, chunk, (size_t)nr);
  }
  tynel_sock_close(fd);

  if (read_err != 0 || resp.len == 0) {
    free(resp.data);
    const char* em = (read_err == 2) ? "httpFetch failed: timeout"
                   : (read_err == 3) ? "httpFetch response body exceeds 64 MiB limit"
                                     : "httpFetch read body failed";
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string(em)));
    return NULL;
  }

  /* Locate header terminator \r\n\r\n */
  size_t hdr_end = 0;
  int found_hdr_end = 0;
  for (size_t i = 0; i + 3u < resp.len; i++) {
    if (resp.data[i] == '\r' && resp.data[i + 1u] == '\n' && resp.data[i + 2u] == '\r' && resp.data[i + 3u] == '\n') {
      hdr_end = i;
      found_hdr_end = 1;
      break;
    }
  }
  if (!found_hdr_end) {
    free(resp.data);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string("httpFetch failed: malformed HTTP response")));
    return NULL;
  }

  /* Parse status line: HTTP/1.1 200 OK */
  const char* head = (const char*)resp.data;
  const char* line_end = strstr(head, "\r\n");
  if (!line_end || (size_t)(line_end - head) > hdr_end) {
    free(resp.data);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string("httpFetch failed: malformed status line")));
    return NULL;
  }
  const char* sp1 = (const char*)memchr(head, ' ', (size_t)(line_end - head));
  if (!sp1) {
    free(resp.data);
    tynel_promise_settle_resolve(out, maker(0, 0.0, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, tynel_ascii_to_string("httpFetch failed: missing status code")));
    return NULL;
  }
  while (sp1 < line_end && *sp1 == ' ') sp1++;
  int status_code = (int)strtol(sp1, NULL, 10);
  TynelString status_text = tynel_utf8_to_string_lossy((const uint8_t*)sp1, (size_t)(line_end - sp1));

  /* Parse response headers */
  int32_t rcap = 16, rcnt = 0;
  TynelString* rnames = (TynelString*)malloc((size_t)rcap * sizeof(TynelString));
  TynelString* rvals = (TynelString*)malloc((size_t)rcap * sizeof(TynelString));
  if (!rnames || !rvals) tynel_data_error();
  int is_chunked = 0;
  const char* cur = line_end + 2;
  const char* hend = head + hdr_end;
  while (cur < hend) {
    const char* nl = strstr(cur, "\r\n");
    if (!nl || nl > hend) nl = hend;
    const char* colon = (const char*)memchr(cur, ':', (size_t)(nl - cur));
    if (colon) {
      size_t kn = (size_t)(colon - cur);
      const char* vs = colon + 1;
      while (vs < nl && (*vs == ' ' || *vs == '\t')) vs++;
      const char* ve = nl;
      while (ve > vs && (ve[-1] == ' ' || ve[-1] == '\t')) ve--;
      if (kn == 17 && tynel_ascii_ncasecmp(cur, "Transfer-Encoding", 17) == 0 &&
          (size_t)(ve - vs) >= 7 && tynel_ascii_ncasecmp(vs, "chunked", 7) == 0) {
        is_chunked = 1;
      }
      if (rcnt >= rcap) {
        rcap *= 2;
        rnames = (TynelString*)realloc(rnames, (size_t)rcap * sizeof(TynelString));
        rvals = (TynelString*)realloc(rvals, (size_t)rcap * sizeof(TynelString));
        if (!rnames || !rvals) tynel_data_error();
      }
      rnames[rcnt] = tynel_utf8_to_string_lossy((const uint8_t*)cur, kn);
      rvals[rcnt] = tynel_utf8_to_string_lossy((const uint8_t*)vs, (size_t)(ve - vs));
      rcnt++;
    }
    cur = (nl < hend) ? (nl + 2) : hend;
  }
  tynel_http_sort_headers(rnames, rvals, rcnt);

  const uint8_t* raw_body = resp.data + hdr_end + 4u;
  size_t raw_body_len = resp.len - (hdr_end + 4u);
  TynelString body_str = { NULL, 0 };
  if (is_chunked) {
    TynelByteBuf decoded = { NULL, 0, 0 };
    if (tynel_http_decode_chunked(raw_body, raw_body_len, &decoded)) {
      body_str = tynel_utf8_to_string_lossy(decoded.data, decoded.len);
    }
    free(decoded.data);
  } else {
    body_str = tynel_utf8_to_string_lossy(raw_body, raw_body_len);
  }
  free(resp.data);
  void* res_obj = maker(1, (double)status_code, status_text, rnames, rvals, rcnt, body_str, (TynelString){ NULL, 0 });
  free(rnames);
  free(rvals);
  tynel_promise_settle_resolve(out, res_obj);
  return NULL;
}

static TynelPromise* tynel_net_http_fetch_raw(
    uint32_t prom_type,
    TynelString method,
    TynelString url,
    const TynelString* h_names,
    const TynelString* h_vals,
    int32_t h_count,
    TynelString body,
    double timeout_ms,
    TynelNetHttpRespMaker maker) {
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  TynelHttpFetchArgs* a = (TynelHttpFetchArgs*)malloc(sizeof(TynelHttpFetchArgs));
  if (!a) tynel_data_error();
  a->out = out;
  a->method = method;
  a->url = url;
  a->h_count = h_count;
  a->h_names = NULL;
  a->h_vals = NULL;
  if (h_count > 0) {
    a->h_names = (TynelString*)malloc((size_t)h_count * sizeof(TynelString));
    a->h_vals = (TynelString*)malloc((size_t)h_count * sizeof(TynelString));
    if (!a->h_names || !a->h_vals) tynel_data_error();
    memcpy(a->h_names, h_names, (size_t)h_count * sizeof(TynelString));
    memcpy(a->h_vals, h_vals, (size_t)h_count * sizeof(TynelString));
  }
  a->body = body;
  a->timeout_ms = timeout_ms;
  a->maker = maker;
  tynel_spawn_worker(tynel_net_http_fetch_worker, a);
  return out;
}

static TynelPromise* tynel_net_http_get_raw(uint32_t prom_type, TynelString url, double timeout_ms, TynelNetHttpRespMaker maker) {
  return tynel_net_http_fetch_raw(prom_type, tynel_ascii_to_string("GET"), url, NULL, NULL, 0, (TynelString){ NULL, 0 }, timeout_ms, maker);
}

static TynelPromise* tynel_net_http_post_raw(
    uint32_t prom_type,
    TynelString url,
    TynelString content_type,
    TynelString body,
    double timeout_ms,
    TynelNetHttpRespMaker maker) {
  if (content_type.length > 0) {
    TynelString hn = tynel_ascii_to_string("Content-Type");
    return tynel_net_http_fetch_raw(prom_type, tynel_ascii_to_string("POST"), url, &hn, &content_type, 1, body, timeout_ms, maker);
  }
  return tynel_net_http_fetch_raw(prom_type, tynel_ascii_to_string("POST"), url, NULL, NULL, 0, body, timeout_ms, maker);
}

/* HTTP Server */
typedef struct TynelHttpConnArgs {
  TynelHttpServerImpl* srv;
  TynelSockFd cfd;
} TynelHttpConnArgs;

static void* tynel_net_http_conn_worker(void* raw) {
  TynelHttpConnArgs* a = (TynelHttpConnArgs*)raw;
  TynelHttpServerImpl* srv = a->srv;
  TynelSockFd cfd = a->cfd;
  free(a);

  TynelByteBuf buf = { NULL, 0, 0 };
  uint8_t tmp[4096];
  size_t hdr_end = 0;
  int found_hdr = 0;
  /* Read headers */
  while (!found_hdr) {
    int pr = tynel_net_poll_one(cfd, POLLIN, 10000);
    if (pr <= 0) break;
    intptr_t nr = tynel_net_recv_once(cfd, tmp, sizeof(tmp));
    if (nr <= 0) break;
    tynel_bb_append(&buf, tmp, (size_t)nr);
    if (buf.len > 1048576u) break;
    for (size_t i = 0; i + 3u < buf.len; i++) {
      if (buf.data[i] == '\r' && buf.data[i + 1u] == '\n' && buf.data[i + 2u] == '\r' && buf.data[i + 3u] == '\n') {
        hdr_end = i;
        found_hdr = 1;
        break;
      }
    }
  }
  if (!found_hdr) {
    free(buf.data);
    tynel_sock_close(cfd);
    return NULL;
  }

  /* Parse request line: METHOD TARGET HTTP/1.1 */
  const char* head = (const char*)buf.data;
  const char* line_end = strstr(head, "\r\n");
  if (!line_end) { free(buf.data); tynel_sock_close(cfd); return NULL; }
  const char* sp1 = (const char*)memchr(head, ' ', (size_t)(line_end - head));
  if (!sp1) { free(buf.data); tynel_sock_close(cfd); return NULL; }
  const char* sp2 = (const char*)memchr(sp1 + 1, ' ', (size_t)(line_end - (sp1 + 1)));
  if (!sp2) { free(buf.data); tynel_sock_close(cfd); return NULL; }

  TynelString method = tynel_utf8_to_string_lossy((const uint8_t*)head, (size_t)(sp1 - head));
  const char* target_s = sp1 + 1;
  size_t target_len = (size_t)(sp2 - target_s);
  const char* qm = (const char*)memchr(target_s, '?', target_len);
  TynelString path = qm ? tynel_utf8_to_string_lossy((const uint8_t*)target_s, (size_t)(qm - target_s))
                        : tynel_utf8_to_string_lossy((const uint8_t*)target_s, target_len);
  TynelString raw_query = qm ? tynel_utf8_to_string_lossy((const uint8_t*)(qm + 1), (size_t)((target_s + target_len) - (qm + 1)))
                             : (TynelString){ NULL, 0 };

  /* Parse request headers */
  int32_t hcap = 16, hcnt = 0;
  TynelString* hnames = (TynelString*)malloc((size_t)hcap * sizeof(TynelString));
  TynelString* hvals = (TynelString*)malloc((size_t)hcap * sizeof(TynelString));
  if (!hnames || !hvals) tynel_data_error();
  size_t content_len = 0;
  int has_cl = 0;
  int is_chunked = 0;
  const char* cur = line_end + 2;
  const char* hend = head + hdr_end;
  while (cur < hend) {
    const char* nl = strstr(cur, "\r\n");
    if (!nl || nl > hend) nl = hend;
    const char* colon = (const char*)memchr(cur, ':', (size_t)(nl - cur));
    if (colon) {
      size_t kn = (size_t)(colon - cur);
      const char* vs = colon + 1;
      while (vs < nl && (*vs == ' ' || *vs == '\t')) vs++;
      const char* ve = nl;
      while (ve > vs && (ve[-1] == ' ' || ve[-1] == '\t')) ve--;
      if (kn == 14 && tynel_ascii_ncasecmp(cur, "Content-Length", 14) == 0) {
        has_cl = 1;
        content_len = (size_t)strtoull(vs, NULL, 10);
      } else if (kn == 17 && tynel_ascii_ncasecmp(cur, "Transfer-Encoding", 17) == 0 &&
                 (size_t)(ve - vs) >= 7 && tynel_ascii_ncasecmp(vs, "chunked", 7) == 0) {
        is_chunked = 1;
      }
      if (hcnt >= hcap) {
        hcap *= 2;
        hnames = (TynelString*)realloc(hnames, (size_t)hcap * sizeof(TynelString));
        hvals = (TynelString*)realloc(hvals, (size_t)hcap * sizeof(TynelString));
        if (!hnames || !hvals) tynel_data_error();
      }
      hnames[hcnt] = tynel_utf8_to_string_lossy((const uint8_t*)cur, kn);
      hvals[hcnt] = tynel_utf8_to_string_lossy((const uint8_t*)vs, (size_t)(ve - vs));
      hcnt++;
    }
    cur = (nl < hend) ? (nl + 2) : hend;
  }
  tynel_http_sort_headers(hnames, hvals, hcnt);

  /* Read remaining body bytes if Content-Length */
  size_t body_start = hdr_end + 4u;
  if (has_cl && content_len <= TYNEL_NET_MAX_HTTP_BODY) {
    while (buf.len - body_start < content_len) {
      intptr_t nr = tynel_net_recv_once(cfd, tmp, sizeof(tmp));
      if (nr <= 0) break;
      tynel_bb_append(&buf, tmp, (size_t)nr);
    }
  }
  TynelString req_body = { NULL, 0 };
  size_t avail_body = buf.len > body_start ? (buf.len - body_start) : 0u;
  if (is_chunked && avail_body > 0) {
    TynelByteBuf decoded = { NULL, 0, 0 };
    if (tynel_http_decode_chunked(buf.data + body_start, avail_body, &decoded)) {
      req_body = tynel_utf8_to_string_lossy(decoded.data, decoded.len);
    }
    free(decoded.data);
  } else if (has_cl) {
    size_t use_len = avail_body < content_len ? avail_body : content_len;
    req_body = tynel_utf8_to_string_lossy(buf.data + body_start, use_len);
  } else if (avail_body > 0) {
    req_body = tynel_utf8_to_string_lossy(buf.data + body_start, avail_body);
  }
  free(buf.data);

  /* Invoke Tynel async handler inside try frame */
  double status_d = 200.0;
  TynelString* resp_hn = NULL;
  TynelString* resp_hv = NULL;
  int32_t resp_hc = 0;
  TynelString resp_body = { NULL, 0 };

  TynelTryFrame tf;
  tf.prev = tynel_try_top;
  tf.caught = NULL;
  tf.gc_root_top = tynel_gc_root_top;
  tynel_try_top = &tf;
  if (TYNEL_SETJMP(tf.env) == 0) {
    srv->invoke(srv->handler, method, path, raw_query, hnames, hvals, hcnt, req_body,
                &status_d, &resp_hn, &resp_hv, &resp_hc, &resp_body);
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
  } else {
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
    status_d = 500.0;
    resp_hc = 0;
    resp_body = tynel_ascii_to_string("internal handler error");
  }
  free(hnames);
  free(hvals);

  int status = 200;
  if (isfinite(status_d) && status_d >= 100.0 && status_d <= 599.0) {
    status = (int)trunc(status_d);
  }
  size_t rblen = 0;
  uint8_t* rbu8 = (resp_body.length > 0) ? tynel_string_to_utf8_cstr(resp_body, &rblen) : NULL;

  TynelByteBuf out = { NULL, 0, 0 };
  char sline[128];
  snprintf(sline, sizeof(sline), "HTTP/1.1 %d %s\r\n", status, tynel_http_reason_phrase(status));
  tynel_bb_append_cstr(&out, sline);
  int wrote_cl = 0;
  for (int32_t i = 0; i < resp_hc; i++) {
    if (resp_hn[i].length == 0) continue;
    size_t nlen = 0, vlen = 0;
    char* nc = (char*)tynel_string_to_utf8_cstr(resp_hn[i], &nlen);
    char* vc = (char*)tynel_string_to_utf8_cstr(resp_hv[i], &vlen);
    if (tynel_ascii_casecmp(nc, "Content-Length") == 0) wrote_cl = 1;
    tynel_bb_append(&out, nc, nlen);
    tynel_bb_append_cstr(&out, ": ");
    tynel_bb_append(&out, vc, vlen);
    tynel_bb_append_cstr(&out, "\r\n");
  }
  free(resp_hn);
  free(resp_hv);
  if (!wrote_cl) {
    char clbuf[64];
    snprintf(clbuf, sizeof(clbuf), "Content-Length: %lu\r\n", (unsigned long)rblen);
    tynel_bb_append_cstr(&out, clbuf);
  }
  tynel_bb_append_cstr(&out, "Connection: close\r\n\r\n");
  if (rblen > 0) tynel_bb_append(&out, rbu8, rblen);

  tynel_net_send_all(cfd, out.data, out.len, NULL);
  free(out.data);
  tynel_sock_shutdown_wr(cfd);
  tynel_sock_close(cfd);
  return NULL;
}

static void* tynel_net_http_accept_loop(void* raw) {
  TynelHttpServerImpl* srv = (TynelHttpServerImpl*)raw;
  for (;;) {
    tynel_os_mutex_lock(&srv->mu);
    TynelSockFd lfd = srv->closed ? TYNEL_INVALID_SOCK : srv->fd;
    tynel_os_mutex_unlock(&srv->mu);
    if (lfd == TYNEL_INVALID_SOCK) break;
    struct sockaddr_storage ss;
    socklen_t slen = (socklen_t)sizeof(ss);
    TynelSockFd cfd = accept(lfd, (struct sockaddr*)&ss, &slen);
    if (cfd == TYNEL_INVALID_SOCK) {
      if (tynel_net_is_eintr(tynel_net_last_err())) continue;
      break;
    }
    tynel_net_set_nosigpipe(cfd);
    TynelHttpConnArgs* ca = (TynelHttpConnArgs*)malloc(sizeof(TynelHttpConnArgs));
    if (!ca) { tynel_sock_close(cfd); continue; }
    ca->srv = srv;
    ca->cfd = cfd;
    tynel_spawn_worker(tynel_net_http_conn_worker, ca);
  }
  return NULL;
}

static TynelPromise* tynel_net_http_serve_raw(
    uint32_t prom_type,
    TynelString addr,
    TynelClosure handler,
    TynelHttpHandlerInvoke invoke,
    TynelNetHttpServerMaker maker) {
  size_t alen = 0;
  char* addr_c = (char*)tynel_string_to_utf8_cstr(addr, &alen);
  TynelString bound = { NULL, 0 };
  TynelString err = { NULL, 0 };
  TynelSockFd fd = tynel_net_listen_tcp_fd(addr_c, &bound, &err);
  if (fd == TYNEL_INVALID_SOCK) {
    return tynel_promise_resolved(prom_type, maker(0, 0.0, (TynelString){ NULL, 0 }, err));
  }
  TynelHttpServerImpl* srv = (TynelHttpServerImpl*)calloc(1, sizeof(TynelHttpServerImpl));
  if (!srv) tynel_data_error();
  tynel_os_mutex_init(&srv->mu);
  srv->fd = fd;
  srv->handler = handler;
  srv->invoke = invoke;
  double id = (double)tynel_reg_httpsrv_add(srv);
  tynel_spawn_worker(tynel_net_http_accept_loop, srv);
  return tynel_promise_resolved(prom_type, maker(1, id, bound, (TynelString){ NULL, 0 }));
}

static TynelPromise* tynel_net_http_server_close_raw(uint32_t prom_type, double srv_id, TynelNetStatusMaker maker) {
  TynelHttpServerImpl* srv = tynel_reg_httpsrv_get(srv_id);
  if (!srv) {
    return tynel_promise_resolved(prom_type, maker(0, tynel_ascii_to_string("httpServerClose: invalid server handle")));
  }
  tynel_os_mutex_lock(&srv->mu);
  TynelSockFd fd = srv->closed ? TYNEL_INVALID_SOCK : srv->fd;
  srv->closed = 1;
  srv->fd = TYNEL_INVALID_SOCK;
  tynel_os_mutex_unlock(&srv->mu);
  if (fd != TYNEL_INVALID_SOCK) {
    tynel_sock_shutdown_rw(fd);
    tynel_sock_close(fd);
  }
  return tynel_promise_resolved(prom_type, maker(1, (TynelString){ NULL, 0 }));
}

#endif /* TYNEL_C99_NET_H */
