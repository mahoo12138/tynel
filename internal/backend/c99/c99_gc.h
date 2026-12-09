/* Tynel C99 Thread-Safe Pluggable Mark-Sweep GC Runtime (Runtime ABI v4)
 * Uses Shadow-Stack Exact Roots (per-thread via pthread_key_t) + Conservative Heap Scan */

#ifndef _WIN32
#include <pthread.h>
#include <sched.h>
#include <time.h>
#include <unistd.h>
#endif

typedef struct TynelGCRootNode {
  struct TynelGCRootNode* prev;
  void* addr;
  size_t size;
} TynelGCRootNode;

typedef struct TynelTryFrame TynelTryFrame;

typedef struct TynelThreadState {
  TynelGCRootNode* gc_root_top;
  TynelTryFrame* try_top;
  struct TynelThreadState* next;
  uint8_t active;
} TynelThreadState;

typedef struct TynelGCGlobalRoot {
  void* addr;
  size_t size;
} TynelGCGlobalRoot;

typedef struct TynelGCBlock {
  struct TynelGCBlock* next;
  size_t size;
  uint8_t marked;
  uint8_t pinned;
  uint32_t pad;
  void* align_pad;
  unsigned char data[];
} TynelGCBlock;

typedef struct TynelGCState {
  TynelGCBlock* head;
  size_t live_bytes;
  size_t live_objects;
  size_t threshold;
  uint64_t gc_count;
  TynelGCGlobalRoot* globals;
  size_t globals_len;
  size_t globals_cap;
  TynelThreadState* threads;
  int64_t active_tasks;
} TynelGCState;

static TynelGCState tynel_gc = { NULL, 0, 0, 1048576u, 0, NULL, 0, 0, NULL, 0 };

#ifndef _WIN32
static pthread_mutex_t tynel_gc_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_once_t tynel_tls_once = PTHREAD_ONCE_INIT;
static pthread_key_t tynel_tls_key;

static void tynel_tls_init(void) {
  pthread_key_create(&tynel_tls_key, NULL);
}

static TynelThreadState* tynel_thread_state(void) {
  pthread_once(&tynel_tls_once, tynel_tls_init);
  TynelThreadState* ts = (TynelThreadState*)pthread_getspecific(tynel_tls_key);
  if (!ts) {
    ts = (TynelThreadState*)calloc(1u, sizeof(TynelThreadState));
    if (!ts) exit(5);
    ts->active = 1;
    pthread_mutex_lock(&tynel_gc_mu);
    ts->next = tynel_gc.threads;
    tynel_gc.threads = ts;
    pthread_mutex_unlock(&tynel_gc_mu);
    pthread_setspecific(tynel_tls_key, ts);
  }
  return ts;
}

static void tynel_thread_state_deactivate(void) {
  pthread_once(&tynel_tls_once, tynel_tls_init);
  TynelThreadState* ts = (TynelThreadState*)pthread_getspecific(tynel_tls_key);
  if (ts) {
    pthread_mutex_lock(&tynel_gc_mu);
    ts->gc_root_top = NULL;
    ts->try_top = NULL;
    ts->active = 0;
    pthread_mutex_unlock(&tynel_gc_mu);
  }
}

#define TYNEL_GC_LOCK() pthread_mutex_lock(&tynel_gc_mu)
#define TYNEL_GC_UNLOCK() pthread_mutex_unlock(&tynel_gc_mu)
#else
static TynelThreadState tynel_main_ts = { NULL, NULL, NULL, 1 };
static TynelThreadState* tynel_thread_state(void) {
  if (!tynel_gc.threads) tynel_gc.threads = &tynel_main_ts;
  return &tynel_main_ts;
}
static void tynel_thread_state_deactivate(void) {}
#define TYNEL_GC_LOCK() ((void)0)
#define TYNEL_GC_UNLOCK() ((void)0)
#endif

#define tynel_gc_root_top (tynel_thread_state()->gc_root_top)
#define tynel_try_top (tynel_thread_state()->try_top)

static size_t tynel_align16(size_t n) {
  return (n + 15u) & ~(size_t)15u;
}

static void tynel_gc_add_global(void* addr, size_t size) {
  if (!addr || size == 0) return;
  TYNEL_GC_LOCK();
  if (tynel_gc.globals_len >= tynel_gc.globals_cap) {
    size_t nc = tynel_gc.globals_cap > 0 ? tynel_gc.globals_cap * 2u : 16u;
    TynelGCGlobalRoot* ng = (TynelGCGlobalRoot*)realloc(tynel_gc.globals, nc * sizeof(TynelGCGlobalRoot));
    if (!ng) { TYNEL_GC_UNLOCK(); exit(5); }
    tynel_gc.globals = ng;
    tynel_gc.globals_cap = nc;
  }
  tynel_gc.globals[tynel_gc.globals_len].addr = addr;
  tynel_gc.globals[tynel_gc.globals_len].size = size;
  tynel_gc.globals_len++;
  TYNEL_GC_UNLOCK();
}

static void* tynel_gc_alloc_raw(void* ctx, size_t size) {
  (void)ctx;
  size_t req = tynel_align16(size == 0 ? 1u : size);
  TynelGCBlock* blk = (TynelGCBlock*)calloc(1u, sizeof(TynelGCBlock) + req);
  if (!blk) exit(5);
  TYNEL_GC_LOCK();
  blk->next = tynel_gc.head;
  blk->size = req;
  blk->marked = 0;
  blk->pinned = 0;
  tynel_gc.head = blk;
  tynel_gc.live_bytes += req;
  tynel_gc.live_objects++;
  TYNEL_GC_UNLOCK();
  return (void*)blk->data;
}

static void* tynel_gc_alloc_obj(void* ctx, size_t size, uint32_t type_id) {
  void* p = tynel_gc_alloc_raw(ctx, size);
  if (size >= sizeof(TynelObjectHeader)) {
    TynelObjectHeader* h = (TynelObjectHeader*)p;
    h->type_id = type_id;
    h->gc_flags = 0;
  }
  return p;
}

static int tynel_gc_cmp_block(const void* a, const void* b) {
  const TynelGCBlock* ba = *(const TynelGCBlock* const*)a;
  const TynelGCBlock* bb = *(const TynelGCBlock* const*)b;
  uintptr_t pa = (uintptr_t)ba->data;
  uintptr_t pb = (uintptr_t)bb->data;
  if (pa < pb) return -1;
  if (pa > pb) return 1;
  return 0;
}

static TynelGCBlock* tynel_gc_find_block(TynelGCBlock** sorted, size_t n, uintptr_t ptr) {
  if (n == 0 || ptr == 0) return NULL;
  size_t lo = 0;
  size_t hi = n;
  while (lo < hi) {
    size_t mid = lo + (hi - lo) / 2u;
    uintptr_t start = (uintptr_t)sorted[mid]->data;
    if (ptr < start) {
      hi = mid;
    } else if (ptr >= start + sorted[mid]->size) {
      lo = mid + 1u;
    } else {
      return sorted[mid];
    }
  }
  return NULL;
}

static void tynel_gc_mark_range(
    const void* base,
    size_t size,
    TynelGCBlock** sorted,
    size_t nblocks,
    TynelGCBlock** worklist,
    size_t* wl_len) {
  if (!base || size < sizeof(uintptr_t)) return;
  const unsigned char* bytes = (const unsigned char*)base;
  size_t step = sizeof(uintptr_t);
  for (size_t off = 0; off + step <= size; off += step) {
    uintptr_t word = 0;
    memcpy(&word, bytes + off, step);
    TynelGCBlock* blk = tynel_gc_find_block(sorted, nblocks, word);
    if (blk && !blk->marked) {
      blk->marked = 1;
      worklist[(*wl_len)++] = blk;
    }
  }
}

static void tynel_gc_mark_try_frames_for(
    TynelTryFrame* head,
    TynelGCBlock** sorted,
    size_t nblocks,
    TynelGCBlock** worklist,
    size_t* wl_len);

static void tynel_gc_collect(void) {
  TYNEL_GC_LOCK();
  /* Avoid sweeping while background worker threads may hold unrooted register pointers. */
  if (tynel_gc.active_tasks > 0) {
    tynel_gc.gc_count++;
    TYNEL_GC_UNLOCK();
    return;
  }
  size_t n = tynel_gc.live_objects;
  if (n == 0) {
    tynel_gc.gc_count++;
    TYNEL_GC_UNLOCK();
    return;
  }
  TynelGCBlock** sorted = (TynelGCBlock**)malloc(n * sizeof(TynelGCBlock*));
  TynelGCBlock** worklist = (TynelGCBlock**)malloc(n * sizeof(TynelGCBlock*));
  if (!sorted || !worklist) {
    free(sorted);
    free(worklist);
    TYNEL_GC_UNLOCK();
    return;
  }
  size_t idx = 0;
  for (TynelGCBlock* cur = tynel_gc.head; cur && idx < n; cur = cur->next) {
    sorted[idx++] = cur;
  }
  n = idx;
  qsort(sorted, n, sizeof(TynelGCBlock*), tynel_gc_cmp_block);

  size_t wl_len = 0;
  for (size_t i = 0; i < n; i++) {
    if (sorted[i]->pinned && !sorted[i]->marked) {
      sorted[i]->marked = 1;
      worklist[wl_len++] = sorted[i];
    }
  }
  for (size_t i = 0; i < tynel_gc.globals_len; i++) {
    tynel_gc_mark_range(tynel_gc.globals[i].addr, tynel_gc.globals[i].size, sorted, n, worklist, &wl_len);
  }
  for (TynelThreadState* ts = tynel_gc.threads; ts; ts = ts->next) {
    if (!ts->active) continue;
    for (TynelGCRootNode* rn = ts->gc_root_top; rn; rn = rn->prev) {
      tynel_gc_mark_range(rn->addr, rn->size, sorted, n, worklist, &wl_len);
    }
    tynel_gc_mark_try_frames_for(ts->try_top, sorted, n, worklist, &wl_len);
  }

  while (wl_len > 0) {
    TynelGCBlock* blk = worklist[--wl_len];
    tynel_gc_mark_range(blk->data, blk->size, sorted, n, worklist, &wl_len);
  }

  free(worklist);
  free(sorted);

  TynelGCBlock** pp = &tynel_gc.head;
  size_t kept_bytes = 0;
  size_t kept_objs = 0;
  while (*pp) {
    TynelGCBlock* cur = *pp;
    if (cur->marked) {
      cur->marked = 0;
      kept_bytes += cur->size;
      kept_objs++;
      pp = &cur->next;
    } else {
      *pp = cur->next;
      free(cur);
    }
  }
  tynel_gc.live_bytes = kept_bytes;
  tynel_gc.live_objects = kept_objs;
  tynel_gc.gc_count++;
  size_t next_thresh = kept_bytes * 2u;
  if (next_thresh < 262144u) next_thresh = 262144u;
  tynel_gc.threshold = next_thresh;
  TYNEL_GC_UNLOCK();
}

static void tynel_gc_safepoint(void) {
  TYNEL_GC_LOCK();
  int need = (tynel_gc.active_tasks == 0 && tynel_gc.live_bytes >= tynel_gc.threshold);
  TYNEL_GC_UNLOCK();
  if (need) {
    tynel_gc_collect();
  }
}

static void tynel_gc_destroy(void* ctx) {
  (void)ctx;
  TYNEL_GC_LOCK();
  if (tynel_gc.active_tasks > 0) {
    TYNEL_GC_UNLOCK();
    return;
  }
  TynelGCBlock* cur = tynel_gc.head;
  while (cur) {
    TynelGCBlock* next = cur->next;
    free(cur);
    cur = next;
  }
  tynel_gc.head = NULL;
  tynel_gc.live_bytes = 0;
  tynel_gc.live_objects = 0;
  free(tynel_gc.globals);
  tynel_gc.globals = NULL;
  tynel_gc.globals_len = 0;
  tynel_gc.globals_cap = 0;
  TynelThreadState* ts = tynel_gc.threads;
  tynel_gc.threads = NULL;
#ifndef _WIN32
  while (ts) {
    TynelThreadState* nxt = ts->next;
    free(ts);
    ts = nxt;
  }
#else
  (void)ts;
#endif
  TYNEL_GC_UNLOCK();
}

static void* tynel_arena_alloc(void* ctx, size_t size) {
  return tynel_gc_alloc_raw(ctx, size);
}

static void tynel_runtime_shutdown(void) {
  tynel_gc_destroy(&tynel_gc);
}

static TynelAllocator tynel_default_allocator(void) {
  TynelAllocator a;
  a.ctx = &tynel_gc;
  a.alloc_obj = tynel_gc_alloc_obj;
  a.alloc_raw = tynel_gc_alloc_raw;
  a.destroy = tynel_gc_destroy;
  return a;
}

static void* tynel_alloc(size_t size, uint32_t type_id) {
  return tynel_gc_alloc_obj(&tynel_gc, size, type_id);
}

static void tynel_async_runtime_gc(void) {
  tynel_gc_collect();
}

static void tynel_gc_task_enter(void) {
  TYNEL_GC_LOCK();
  tynel_gc.active_tasks++;
  TYNEL_GC_UNLOCK();
}

static void tynel_gc_task_leave(void) {
  TYNEL_GC_LOCK();
  if (tynel_gc.active_tasks > 0) tynel_gc.active_tasks--;
  TYNEL_GC_UNLOCK();
}
