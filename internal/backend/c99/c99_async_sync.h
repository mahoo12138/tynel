#ifndef TYNEL_C99_ASYNC_SYNC_H
#define TYNEL_C99_ASYNC_SYNC_H

/* ------------------------------------------------------------------ */
/* @tynel/async (37) & @tynel/sync (61) Concurrent C99 Runtime        */
/* Zero external dependencies; ISO C99 + POSIX pthreads               */
/* ------------------------------------------------------------------ */

#define TYNEL_SAFE_INT_MAX 9007199254740991LL
#define TYNEL_SAFE_INT_MIN (-9007199254740991LL)

static TynelError* tynel_make_std_error(const char* msg) {
  return tynel_new_error(0, 0, tynel_ascii_to_string("Error"), tynel_ascii_to_string(msg));
}

static TynelError* tynel_make_range_error(const char* msg) {
  return tynel_new_error(0, 2, tynel_ascii_to_string("RangeError"), tynel_ascii_to_string(msg));
}

static TynelError* tynel_make_abort_error(TynelString reason) {
  if (reason.length == 0) {
    reason = tynel_ascii_to_string("aborted");
  }
  return tynel_new_error(0, 0, tynel_ascii_to_string("AbortError"), reason);
}

static int tynel_check_safe_int(double v, int64_t* out) {
  if (!isfinite(v) || trunc(v) != v) return 0;
  if (v > (double)TYNEL_SAFE_INT_MAX || v < (double)TYNEL_SAFE_INT_MIN) return 0;
  *out = (int64_t)v;
  return 1;
}

static int tynel_check_nonneg_ms(double ms) {
  return isfinite(ms) && ms >= 0.0 && ms <= 2147483647.0;
}

#ifndef _WIN32
static void tynel_abs_deadline_ms(double ms, struct timespec* ts) {
  clock_gettime(CLOCK_REALTIME, ts);
  int64_t add_ns = (int64_t)(ms * 1000000.0);
  if (add_ns < 0) add_ns = 0;
  ts->tv_sec += (time_t)(add_ns / 1000000000LL);
  ts->tv_nsec += (long)(add_ns % 1000000000LL);
  if (ts->tv_nsec >= 1000000000L) {
    ts->tv_sec += 1;
    ts->tv_nsec -= 1000000000L;
  }
}

typedef struct TynelWorkerStart {
  void* (*fn)(void*);
  void* arg;
} TynelWorkerStart;

static void* tynel_worker_trampoline(void* raw) {
  TynelWorkerStart* ws = (TynelWorkerStart*)raw;
  void* (*fn)(void*) = ws->fn;
  void* arg = ws->arg;
  free(ws);
  (void)tynel_thread_state();
  fn(arg);
  tynel_thread_state_deactivate();
  tynel_gc_task_leave();
  return NULL;
}

static void tynel_spawn_worker(void* (*fn)(void*), void* arg) {
  TynelWorkerStart* ws = (TynelWorkerStart*)malloc(sizeof(TynelWorkerStart));
  if (!ws) tynel_data_error();
  ws->fn = fn;
  ws->arg = arg;
  tynel_gc_task_enter();
  pthread_t tid;
  pthread_attr_t attr;
  pthread_attr_init(&attr);
  pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
  if (pthread_create(&tid, &attr, tynel_worker_trampoline, ws) != 0) {
    pthread_attr_destroy(&attr);
    free(ws);
    tynel_gc_task_leave();
    tynel_data_error();
  }
  pthread_attr_destroy(&attr);
}
#else
static void tynel_spawn_worker(void* (*fn)(void*), void* arg) {
  tynel_gc_task_enter();
  fn(arg);
  tynel_gc_task_leave();
}
#endif

/* ================================================================== */
/* PART 1: @tynel/async Core Primitives                               */
/* ================================================================== */

typedef struct TynelSleepArgs {
  TynelPromise* prom;
  TynelPromise* sig;
  double ms;
} TynelSleepArgs;

static void* tynel_sleep_worker(void* raw) {
  TynelSleepArgs* a = (TynelSleepArgs*)raw;
  TynelPromise* prom = a->prom;
  TynelPromise* sig = a->sig;
  double ms = a->ms;
  free(a);
#ifndef _WIN32
  if (sig) {
    struct timespec dl;
    tynel_abs_deadline_ms(ms, &dl);
    pthread_mutex_lock(&tynel_promise_mu);
    while (sig->state == 0) {
      int rc = pthread_cond_timedwait(&tynel_promise_cv, &tynel_promise_mu, &dl);
      if (rc != 0) break;
    }
    int cancelled = (sig->state == 2);
    TynelError* cerr = sig->err;
    pthread_mutex_unlock(&tynel_promise_mu);
    if (cancelled) {
      tynel_promise_settle_reject(prom, cerr ? cerr : tynel_make_abort_error((TynelString){ NULL, 0 }));
      return NULL;
    }
  } else if (ms > 0.0) {
    struct timespec req;
    int64_t ns = (int64_t)(ms * 1000000.0);
    req.tv_sec = (time_t)(ns / 1000000000LL);
    req.tv_nsec = (long)(ns % 1000000000LL);
    nanosleep(&req, NULL);
  } else {
    sched_yield();
  }
#else
  (void)sig; (void)ms;
#endif
  tynel_promise_settle_resolve(prom, NULL);
  return NULL;
}

static TynelPromise* tynel_async_sleep(double ms) {
  if (!tynel_check_nonneg_ms(ms)) {
    return tynel_promise_rejected(0, tynel_make_range_error("sleep duration must be a non-negative finite number"));
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  TynelSleepArgs* a = (TynelSleepArgs*)malloc(sizeof(TynelSleepArgs));
  if (!a) tynel_data_error();
  a->prom = p;
  a->sig = NULL;
  a->ms = ms;
  tynel_spawn_worker(tynel_sleep_worker, a);
  return p;
}

static TynelPromise* tynel_async_sleep_cancellable(double ms, TynelPromise* sig) {
  if (!tynel_check_nonneg_ms(ms)) {
    return tynel_promise_rejected(0, tynel_make_range_error("sleep duration must be a non-negative finite number"));
  }
  if (sig && tynel_promise_state_load(sig) == 2) {
    return tynel_promise_rejected(0, sig->err ? sig->err : tynel_make_abort_error((TynelString){ NULL, 0 }));
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  TynelSleepArgs* a = (TynelSleepArgs*)malloc(sizeof(TynelSleepArgs));
  if (!a) tynel_data_error();
  a->prom = p;
  a->sig = sig;
  a->ms = ms;
  tynel_spawn_worker(tynel_sleep_worker, a);
  return p;
}

static TynelPromise* tynel_async_yield_now(void) {
#ifndef _WIN32
  sched_yield();
#endif
  return tynel_promise_resolved(0, NULL);
}

typedef struct TynelTimeoutArgs {
  TynelPromise* out;
  TynelPromise* target;
  double ms;
} TynelTimeoutArgs;

static void* tynel_timeout_worker(void* raw) {
  TynelTimeoutArgs* a = (TynelTimeoutArgs*)raw;
  TynelPromise* out = a->out;
  TynelPromise* target = a->target;
  double ms = a->ms;
  free(a);
#ifndef _WIN32
  struct timespec dl;
  tynel_abs_deadline_ms(ms, &dl);
  pthread_mutex_lock(&tynel_promise_mu);
  while (target->state == 0) {
    int rc = pthread_cond_timedwait(&tynel_promise_cv, &tynel_promise_mu, &dl);
    if (rc != 0) break;
  }
  int32_t st = target->state;
  void* val = target->value;
  TynelError* err = target->err;
  pthread_mutex_unlock(&tynel_promise_mu);
  if (st == 1) {
    tynel_promise_settle_resolve(out, val);
  } else if (st == 2) {
    tynel_promise_settle_reject(out, err);
  } else {
    tynel_promise_settle_reject(out, tynel_make_std_error("timeout"));
  }
#else
  (void)ms;
  if (target->state == 1) tynel_promise_settle_resolve(out, target->value);
  else if (target->state == 2) tynel_promise_settle_reject(out, target->err);
  else tynel_promise_settle_reject(out, tynel_make_std_error("timeout"));
#endif
  return NULL;
}

static TynelPromise* tynel_async_with_timeout(uint32_t type_id, TynelPromise* target, double ms) {
  if (!tynel_check_nonneg_ms(ms)) {
    return tynel_promise_rejected(type_id, tynel_make_range_error("timeout must be a non-negative finite number"));
  }
  if (!target) {
    return tynel_promise_rejected(type_id, tynel_make_std_error("nil promise"));
  }
  int32_t st = tynel_promise_state_load(target);
  if (st == 1) return tynel_promise_resolved(type_id, target->value);
  if (st == 2) return tynel_promise_rejected(type_id, target->err);
  TynelPromise* out = tynel_promise_new_pending(type_id);
  TynelTimeoutArgs* a = (TynelTimeoutArgs*)malloc(sizeof(TynelTimeoutArgs));
  if (!a) tynel_data_error();
  a->out = out;
  a->target = target;
  a->ms = ms;
  tynel_spawn_worker(tynel_timeout_worker, a);
  return out;
}

static void tynel_async_cancel_sig(TynelPromise* sig, TynelString reason) {
  if (!sig) return;
  tynel_promise_settle_reject(sig, tynel_make_abort_error(reason));
}

static uint8_t tynel_async_sig_is_cancelled(TynelPromise* sig) {
  if (!sig) return 0;
  return tynel_promise_state_load(sig) == 2 ? 1 : 0;
}

static uint8_t tynel_async_sig_reason(TynelPromise* sig, TynelString* out_reason) {
  *out_reason = (TynelString){ NULL, 0 };
  if (!sig) return 0;
  if (tynel_promise_state_load(sig) != 2) return 0;
  if (sig->err) *out_reason = sig->err->message;
  return 1;
}

static void tynel_async_sig_throw_if_cancelled(TynelPromise* sig) {
  if (sig && tynel_promise_state_load(sig) == 2) {
    tynel_throw(sig->err ? sig->err : tynel_make_abort_error((TynelString){ NULL, 0 }));
  }
}

typedef struct TynelLinkCancelArgs {
  TynelPromise* parent;
  TynelPromise* child;
} TynelLinkCancelArgs;

static void* tynel_link_cancel_worker(void* raw) {
  TynelLinkCancelArgs* a = (TynelLinkCancelArgs*)raw;
  TynelPromise* parent = a->parent;
  TynelPromise* child = a->child;
  free(a);
#ifndef _WIN32
  pthread_mutex_lock(&tynel_promise_mu);
  while (parent->state == 0 && child->state == 0) {
    pthread_cond_wait(&tynel_promise_cv, &tynel_promise_mu);
  }
  int p_cancelled = (parent->state == 2);
  TynelError* perr = parent->err;
  pthread_mutex_unlock(&tynel_promise_mu);
  if (p_cancelled) {
    tynel_promise_settle_reject(child, perr ? perr : tynel_make_abort_error((TynelString){ NULL, 0 }));
  }
#else
  (void)parent; (void)child;
#endif
  return NULL;
}

static void tynel_async_link_parent_signal(TynelPromise* parent, TynelPromise* child) {
  if (!parent || !child) return;
  if (tynel_promise_state_load(parent) == 2) {
    tynel_promise_settle_reject(child, parent->err ? parent->err : tynel_make_abort_error((TynelString){ NULL, 0 }));
    return;
  }
  TynelLinkCancelArgs* a = (TynelLinkCancelArgs*)malloc(sizeof(TynelLinkCancelArgs));
  if (!a) tynel_data_error();
  a->parent = parent;
  a->child = child;
  tynel_spawn_worker(tynel_link_cancel_worker, a);
}

static void tynel_async_runtime_stats_raw(
    double* active_tasks,
    double* cpu_count,
    double* gc_count,
    double* heap_bytes,
    double* heap_objs) {
  TYNEL_GC_LOCK();
  *active_tasks = (double)tynel_gc.active_tasks;
  *gc_count = (double)tynel_gc.gc_count;
  *heap_bytes = (double)tynel_gc.live_bytes;
  *heap_objs = (double)tynel_gc.live_objects;
  TYNEL_GC_UNLOCK();
#if !defined(_WIN32) && defined(_SC_NPROCESSORS_ONLN)
  long ncpu = sysconf(_SC_NPROCESSORS_ONLN);
  *cpu_count = (double)(ncpu > 0 ? ncpu : 1);
#else
  *cpu_count = 1.0;
#endif
}

/* ================================================================== */
/* PART 2: TaskGroup, Timer, Ticker Registries                        */
/* ================================================================== */

typedef struct TynelTaskGroupImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
  pthread_cond_t cv;
#endif
  int32_t limit;
  int32_t running;
  int32_t pending;
  uint8_t closed;
  TynelPromise* signal;
  TynelError* first_err;
} TynelTaskGroupImpl;

typedef struct TynelTimerImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
  pthread_cond_t cv;
  struct timespec deadline;
#endif
  uint8_t active;
  uint8_t stopped;
  uint8_t destroyed;
  uint64_t gen;
} TynelTimerImpl;

typedef struct TynelTickerImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
  pthread_cond_t cv;
  struct timespec next_tick;
#endif
  double interval_ms;
  uint8_t stopped;
  uint8_t destroyed;
} TynelTickerImpl;

#define TYNEL_REG_DECL(Name, Type) \
  static Type** tynel_reg_##Name##_items = NULL; \
  static int32_t tynel_reg_##Name##_len = 0; \
  static int32_t tynel_reg_##Name##_cap = 0; \
  static int32_t tynel_reg_##Name##_add(Type* item) { \
    TYNEL_GC_LOCK(); \
    if (tynel_reg_##Name##_len >= tynel_reg_##Name##_cap) { \
      int32_t nc = tynel_reg_##Name##_cap > 0 ? tynel_reg_##Name##_cap * 2 : 16; \
      Type** ni = (Type**)realloc(tynel_reg_##Name##_items, (size_t)nc * sizeof(Type*)); \
      if (!ni) { TYNEL_GC_UNLOCK(); tynel_data_error(); } \
      tynel_reg_##Name##_items = ni; \
      tynel_reg_##Name##_cap = nc; \
    } \
    int32_t id = tynel_reg_##Name##_len + 1; \
    tynel_reg_##Name##_items[tynel_reg_##Name##_len++] = item; \
    TYNEL_GC_UNLOCK(); \
    return id; \
  } \
  static Type* tynel_reg_##Name##_get(double id_d) { \
    int32_t id = (int32_t)id_d; \
    TYNEL_GC_LOCK(); \
    Type* res = (id >= 1 && id <= tynel_reg_##Name##_len) ? tynel_reg_##Name##_items[id - 1] : NULL; \
    TYNEL_GC_UNLOCK(); \
    return res; \
  }

TYNEL_REG_DECL(tg, TynelTaskGroupImpl)
TYNEL_REG_DECL(timer, TynelTimerImpl)
TYNEL_REG_DECL(ticker, TynelTickerImpl)

static double tynel_tg_new_raw(double limit_d, TynelPromise* parent_sig, TynelPromise** out_sig) {
  int64_t lim = 0;
  if (!tynel_check_safe_int(limit_d, &lim) || lim < 0) {
    tynel_throw(tynel_make_range_error("taskGroup limit must be a non-negative integer"));
  }
  TynelTaskGroupImpl* g = (TynelTaskGroupImpl*)calloc(1, sizeof(TynelTaskGroupImpl));
  if (!g) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&g->mu, NULL);
  pthread_cond_init(&g->cv, NULL);
#endif
  g->limit = (int32_t)lim;
  g->signal = tynel_promise_new_pending(0);
  if (parent_sig) {
    tynel_async_link_parent_signal(parent_sig, g->signal);
  }
  *out_sig = g->signal;
  return (double)tynel_reg_tg_add(g);
}

static void tynel_tg_cancel_raw(double id_d, TynelString reason) {
  TynelTaskGroupImpl* g = tynel_reg_tg_get(id_d);
  if (!g) return;
#ifndef _WIN32
  pthread_mutex_lock(&g->mu);
  uint8_t done = (g->closed && g->pending == 0) ? 1 : 0;
  pthread_mutex_unlock(&g->mu);
  if (done) return;
#endif
  tynel_async_cancel_sig(g->signal, reason);
}

typedef struct TynelTGSpawnArgs {
  TynelTaskGroupImpl* g;
  TynelClosure fn;
  TynelPromise* (*invoke)(TynelClosure, TynelPromise*);
} TynelTGSpawnArgs;

static void* tynel_tg_worker(void* raw) {
  TynelTGSpawnArgs* a = (TynelTGSpawnArgs*)raw;
  TynelTaskGroupImpl* g = a->g;
  TynelClosure fn = a->fn;
  TynelPromise* (*invoke)(TynelClosure, TynelPromise*) = a->invoke;
  free(a);

#ifndef _WIN32
  pthread_mutex_lock(&g->mu);
  while (g->limit > 0 && g->running >= g->limit) {
    pthread_cond_wait(&g->cv, &g->mu);
  }
  g->running++;
  pthread_mutex_unlock(&g->mu);
#endif

  TynelError* caught = NULL;
  TynelTryFrame tf;
  tf.prev = tynel_try_top;
  tf.caught = NULL;
  tf.gc_root_top = tynel_gc_root_top;
  tynel_try_top = &tf;
  if (TYNEL_SETJMP(tf.env) == 0) {
    TynelPromise* p = invoke(fn, g->signal);
    if (p) {
      tynel_promise_wait_settled(p);
      if (p->state == 2) {
        caught = p->err ? p->err : tynel_make_std_error("task failed");
      }
    }
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
  } else {
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
    caught = tf.caught ? tf.caught : tynel_make_std_error("task threw");
  }

#ifndef _WIN32
  pthread_mutex_lock(&g->mu);
  if (caught && !g->first_err) {
    g->first_err = caught;
  }
  g->running--;
  g->pending--;
  pthread_cond_broadcast(&g->cv);
  pthread_mutex_unlock(&g->mu);
#endif
  if (caught) {
    tynel_async_cancel_sig(g->signal, caught->message);
  }
  return NULL;
}

static void tynel_tg_spawn_raw(
    double id_d,
    TynelClosure fn,
    TynelPromise* (*invoke)(TynelClosure, TynelPromise*)) {
  TynelTaskGroupImpl* g = tynel_reg_tg_get(id_d);
  if (!g) tynel_throw(tynel_make_std_error("invalid TaskGroup"));
#ifndef _WIN32
  pthread_mutex_lock(&g->mu);
  if (g->closed) {
    pthread_mutex_unlock(&g->mu);
    tynel_throw(tynel_make_std_error("cannot spawn on closed TaskGroup"));
  }
  g->pending++;
  pthread_mutex_unlock(&g->mu);
#endif
  TynelTGSpawnArgs* a = (TynelTGSpawnArgs*)malloc(sizeof(TynelTGSpawnArgs));
  if (!a) tynel_data_error();
  a->g = g;
  a->fn = fn;
  a->invoke = invoke;
  tynel_spawn_worker(tynel_tg_worker, a);
}

typedef struct TynelTGWaitArgs {
  TynelTaskGroupImpl* g;
  TynelPromise* out;
} TynelTGWaitArgs;

static void* tynel_tg_wait_worker(void* raw) {
  TynelTGWaitArgs* a = (TynelTGWaitArgs*)raw;
  TynelTaskGroupImpl* g = a->g;
  TynelPromise* out = a->out;
  free(a);
#ifndef _WIN32
  pthread_mutex_lock(&g->mu);
  g->closed = 1;
  while (g->pending > 0) {
    pthread_cond_wait(&g->cv, &g->mu);
  }
  TynelError* err = g->first_err;
  pthread_mutex_unlock(&g->mu);
#else
  TynelError* err = g->first_err;
#endif
  if (err) {
    tynel_promise_settle_reject(out, err);
  } else {
    tynel_promise_settle_resolve(out, NULL);
  }
  return NULL;
}

static TynelPromise* tynel_tg_wait_raw(double id_d) {
  TynelTaskGroupImpl* g = tynel_reg_tg_get(id_d);
  if (!g) return tynel_promise_rejected(0, tynel_make_std_error("invalid TaskGroup"));
  TynelPromise* out = tynel_promise_new_pending(0);
  TynelTGWaitArgs* a = (TynelTGWaitArgs*)malloc(sizeof(TynelTGWaitArgs));
  if (!a) tynel_data_error();
  a->g = g;
  a->out = out;
  tynel_spawn_worker(tynel_tg_wait_worker, a);
  return out;
}

/* Timer */
static double tynel_timer_new_raw(double ms) {
  if (!tynel_check_nonneg_ms(ms)) {
    tynel_throw(tynel_make_range_error("timer duration must be a non-negative finite number"));
  }
  TynelTimerImpl* tm = (TynelTimerImpl*)calloc(1, sizeof(TynelTimerImpl));
  if (!tm) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&tm->mu, NULL);
  pthread_cond_init(&tm->cv, NULL);
  tynel_abs_deadline_ms(ms, &tm->deadline);
#endif
  tm->active = 1;
  tm->gen = 1;
  return (double)tynel_reg_timer_add(tm);
}

typedef struct TynelTimerWaitArgs {
  TynelTimerImpl* tm;
  TynelPromise* out;
} TynelTimerWaitArgs;

static void* tynel_box_bool_raw(uint8_t v) {
  uint8_t* p = (uint8_t*)tynel_arena_alloc(&tynel_global_arena, sizeof(uint8_t));
  *p = v;
  return (void*)p;
}

static void* tynel_timer_wait_worker(void* raw) {
  TynelTimerWaitArgs* a = (TynelTimerWaitArgs*)raw;
  TynelTimerImpl* tm = a->tm;
  TynelPromise* out = a->out;
  free(a);
  uint8_t fired = 0;
#ifndef _WIN32
  pthread_mutex_lock(&tm->mu);
  while (tm->active && !tm->stopped && !tm->destroyed) {
    struct timespec dl = tm->deadline;
    uint64_t g = tm->gen;
    int rc = pthread_cond_timedwait(&tm->cv, &tm->mu, &dl);
    if (tm->stopped || tm->destroyed) {
      fired = 0;
      break;
    }
    if (tm->gen != g) {
      continue; /* reset */
    }
    if (rc != 0) {
      tm->active = 0;
      fired = 1;
      break;
    }
  }
  pthread_mutex_unlock(&tm->mu);
#endif
  tynel_promise_settle_resolve(out, tynel_box_bool_raw(fired));
  return NULL;
}

static TynelPromise* tynel_timer_wait_raw(uint32_t prom_type, double id_d) {
  TynelTimerImpl* tm = tynel_reg_timer_get(id_d);
  if (!tm || tm->destroyed) return tynel_promise_resolved(prom_type, tynel_box_bool_raw(0));
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  TynelTimerWaitArgs* a = (TynelTimerWaitArgs*)malloc(sizeof(TynelTimerWaitArgs));
  if (!a) tynel_data_error();
  a->tm = tm;
  a->out = out;
  tynel_spawn_worker(tynel_timer_wait_worker, a);
  return out;
}

static uint8_t tynel_timer_reset_raw(double id_d, double ms) {
  if (!tynel_check_nonneg_ms(ms)) {
    tynel_throw(tynel_make_range_error("timer duration must be a non-negative finite number"));
  }
  TynelTimerImpl* tm = tynel_reg_timer_get(id_d);
  if (!tm || tm->destroyed) return 0;
  uint8_t was_active = 0;
#ifndef _WIN32
  pthread_mutex_lock(&tm->mu);
  was_active = tm->active;
  tm->active = 1;
  tm->stopped = 0;
  tm->gen++;
  tynel_abs_deadline_ms(ms, &tm->deadline);
  pthread_cond_broadcast(&tm->cv);
  pthread_mutex_unlock(&tm->mu);
#endif
  return was_active;
}

static uint8_t tynel_timer_stop_raw(double id_d) {
  TynelTimerImpl* tm = tynel_reg_timer_get(id_d);
  if (!tm || tm->destroyed) return 0;
  uint8_t was_active = 0;
#ifndef _WIN32
  pthread_mutex_lock(&tm->mu);
  was_active = tm->active;
  tm->active = 0;
  tm->stopped = 1;
  pthread_cond_broadcast(&tm->cv);
  pthread_mutex_unlock(&tm->mu);
#endif
  return was_active;
}

static void tynel_timer_destroy_raw(double id_d) {
  TynelTimerImpl* tm = tynel_reg_timer_get(id_d);
  if (!tm) return;
#ifndef _WIN32
  pthread_mutex_lock(&tm->mu);
  tm->active = 0;
  tm->stopped = 1;
  tm->destroyed = 1;
  pthread_cond_broadcast(&tm->cv);
  pthread_mutex_unlock(&tm->mu);
#endif
}

/* Ticker */
static double tynel_ticker_new_raw(double interval_ms) {
  if (!isfinite(interval_ms) || interval_ms <= 0.0 || interval_ms > 2147483647.0) {
    tynel_throw(tynel_make_range_error("ticker interval must be a positive finite number"));
  }
  TynelTickerImpl* tk = (TynelTickerImpl*)calloc(1, sizeof(TynelTickerImpl));
  if (!tk) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&tk->mu, NULL);
  pthread_cond_init(&tk->cv, NULL);
  tynel_abs_deadline_ms(interval_ms, &tk->next_tick);
#endif
  tk->interval_ms = interval_ms;
  return (double)tynel_reg_ticker_add(tk);
}

typedef struct TynelTickerWaitArgs {
  TynelTickerImpl* tk;
  TynelPromise* out;
} TynelTickerWaitArgs;

static void* tynel_ticker_next_worker(void* raw) {
  TynelTickerWaitArgs* a = (TynelTickerWaitArgs*)raw;
  TynelTickerImpl* tk = a->tk;
  TynelPromise* out = a->out;
  free(a);
  uint8_t ticked = 0;
#ifndef _WIN32
  pthread_mutex_lock(&tk->mu);
  while (!tk->stopped && !tk->destroyed) {
    struct timespec dl = tk->next_tick;
    int rc = pthread_cond_timedwait(&tk->cv, &tk->mu, &dl);
    if (tk->stopped || tk->destroyed) {
      ticked = 0;
      break;
    }
    if (rc != 0) {
      tynel_abs_deadline_ms(tk->interval_ms, &tk->next_tick);
      ticked = 1;
      break;
    }
  }
  pthread_mutex_unlock(&tk->mu);
#endif
  tynel_promise_settle_resolve(out, tynel_box_bool_raw(ticked));
  return NULL;
}

static TynelPromise* tynel_ticker_next_raw(uint32_t prom_type, double id_d) {
  TynelTickerImpl* tk = tynel_reg_ticker_get(id_d);
  if (!tk || tk->stopped || tk->destroyed) return tynel_promise_resolved(prom_type, tynel_box_bool_raw(0));
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  TynelTickerWaitArgs* a = (TynelTickerWaitArgs*)malloc(sizeof(TynelTickerWaitArgs));
  if (!a) tynel_data_error();
  a->tk = tk;
  a->out = out;
  tynel_spawn_worker(tynel_ticker_next_worker, a);
  return out;
}

static void tynel_ticker_stop_raw(double id_d) {
  TynelTickerImpl* tk = tynel_reg_ticker_get(id_d);
  if (!tk) return;
#ifndef _WIN32
  pthread_mutex_lock(&tk->mu);
  tk->stopped = 1;
  pthread_cond_broadcast(&tk->cv);
  pthread_mutex_unlock(&tk->mu);
#endif
}

static void tynel_ticker_destroy_raw(double id_d) {
  TynelTickerImpl* tk = tynel_reg_ticker_get(id_d);
  if (!tk) return;
#ifndef _WIN32
  pthread_mutex_lock(&tk->mu);
  tk->stopped = 1;
  tk->destroyed = 1;
  pthread_cond_broadcast(&tk->cv);
  pthread_mutex_unlock(&tk->mu);
#endif
}

/* ================================================================== */
/* PART 3: @tynel/sync Atomics, Mutex, RWMutex, WaitGroup, Once,      */
/*         Semaphore, Cond                                            */
/* ================================================================== */

typedef struct TynelAtomicIntImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  int64_t val;
  uint8_t destroyed;
} TynelAtomicIntImpl;

typedef struct TynelAtomicBoolImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  uint8_t val;
  uint8_t destroyed;
} TynelAtomicBoolImpl;

typedef struct TynelPromNode {
  TynelPromise* p;
  int32_t kind; /* 0=exclusive/generic, 1=reader, or permits count for Semaphore */
  struct TynelPromNode* next;
} TynelPromNode;

typedef struct TynelMutexImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  uint8_t locked;
  uint8_t destroyed;
  TynelPromNode* head;
  TynelPromNode* tail;
} TynelMutexImpl;

typedef struct TynelRWMutexImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  int32_t readers;
  uint8_t writer;
  uint8_t destroyed;
  TynelPromNode* head;
  TynelPromNode* tail;
} TynelRWMutexImpl;

typedef struct TynelWaitGroupImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  int64_t count;
  uint8_t destroyed;
  TynelPromNode* head;
  TynelPromNode* tail;
} TynelWaitGroupImpl;

typedef struct TynelOnceImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
  pthread_cond_t cv;
#endif
  uint8_t done;
  uint8_t running;
  uint8_t destroyed;
} TynelOnceImpl;

typedef struct TynelSemaphoreImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  int64_t max_permits;
  int64_t avail;
  uint8_t destroyed;
  TynelPromNode* head;
  TynelPromNode* tail;
} TynelSemaphoreImpl;

typedef struct TynelCondImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  double mutex_id;
  uint8_t destroyed;
  TynelPromNode* head;
  TynelPromNode* tail;
} TynelCondImpl;

TYNEL_REG_DECL(aint, TynelAtomicIntImpl)
TYNEL_REG_DECL(abool, TynelAtomicBoolImpl)
TYNEL_REG_DECL(mutex, TynelMutexImpl)
TYNEL_REG_DECL(rwmutex, TynelRWMutexImpl)
TYNEL_REG_DECL(wg, TynelWaitGroupImpl)
TYNEL_REG_DECL(once, TynelOnceImpl)
TYNEL_REG_DECL(sem, TynelSemaphoreImpl)
TYNEL_REG_DECL(cond, TynelCondImpl)

static void tynel_pqueue_push(TynelPromNode** head, TynelPromNode** tail, TynelPromise* p, int32_t kind) {
  TynelPromNode* n = (TynelPromNode*)malloc(sizeof(TynelPromNode));
  if (!n) tynel_data_error();
  n->p = p;
  n->kind = kind;
  n->next = NULL;
  if (*tail) {
    (*tail)->next = n;
    *tail = n;
  } else {
    *head = *tail = n;
  }
}

static TynelPromNode* tynel_pqueue_pop(TynelPromNode** head, TynelPromNode** tail) {
  TynelPromNode* n = *head;
  if (!n) return NULL;
  *head = n->next;
  if (!*head) *tail = NULL;
  n->next = NULL;
  return n;
}

/* AtomicInt */
static double tynel_sync_atomic_int_new_raw(double init) {
  int64_t v = 0;
  if (!tynel_check_safe_int(init, &v)) {
    tynel_throw(tynel_make_range_error("AtomicInt value must be a safe integer"));
  }
  TynelAtomicIntImpl* a = (TynelAtomicIntImpl*)calloc(1, sizeof(TynelAtomicIntImpl));
  if (!a) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&a->mu, NULL);
#endif
  a->val = v;
  return (double)tynel_reg_aint_add(a);
}

static double tynel_sync_atomic_int_load_raw(double id_d) {
  TynelAtomicIntImpl* a = tynel_reg_aint_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicInt destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
  int64_t v = a->val;
  pthread_mutex_unlock(&a->mu);
  return (double)v;
#else
  return (double)a->val;
#endif
}

static void tynel_sync_atomic_int_store_raw(double id_d, double val_d) {
  int64_t v = 0;
  if (!tynel_check_safe_int(val_d, &v)) {
    tynel_throw(tynel_make_range_error("AtomicInt value must be a safe integer"));
  }
  TynelAtomicIntImpl* a = tynel_reg_aint_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicInt destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
  a->val = v;
  pthread_mutex_unlock(&a->mu);
#else
  a->val = v;
#endif
}

static double tynel_sync_atomic_int_add_raw(double id_d, double delta_d) {
  int64_t d = 0;
  if (!tynel_check_safe_int(delta_d, &d)) {
    tynel_throw(tynel_make_range_error("AtomicInt delta must be a safe integer"));
  }
  TynelAtomicIntImpl* a = tynel_reg_aint_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicInt destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
#endif
  int64_t nv = a->val + d;
  if (nv > TYNEL_SAFE_INT_MAX || nv < TYNEL_SAFE_INT_MIN) {
#ifndef _WIN32
    pthread_mutex_unlock(&a->mu);
#endif
    tynel_throw(tynel_make_range_error("AtomicInt overflow"));
  }
  a->val = nv;
#ifndef _WIN32
  pthread_mutex_unlock(&a->mu);
#endif
  return (double)nv;
}

static double tynel_sync_atomic_int_swap_raw(double id_d, double nv_d) {
  int64_t nv = 0;
  if (!tynel_check_safe_int(nv_d, &nv)) {
    tynel_throw(tynel_make_range_error("AtomicInt value must be a safe integer"));
  }
  TynelAtomicIntImpl* a = tynel_reg_aint_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicInt destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
  int64_t old = a->val;
  a->val = nv;
  pthread_mutex_unlock(&a->mu);
  return (double)old;
#else
  int64_t old = a->val;
  a->val = nv;
  return (double)old;
#endif
}

static uint8_t tynel_sync_atomic_int_cas_raw(double id_d, double old_d, double nv_d) {
  int64_t ov = 0, nv = 0;
  if (!tynel_check_safe_int(old_d, &ov) || !tynel_check_safe_int(nv_d, &nv)) {
    tynel_throw(tynel_make_range_error("AtomicInt value must be a safe integer"));
  }
  TynelAtomicIntImpl* a = tynel_reg_aint_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicInt destroyed"));
  uint8_t ok = 0;
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
#endif
  if (a->val == ov) {
    a->val = nv;
    ok = 1;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&a->mu);
#endif
  return ok;
}

static void tynel_sync_atomic_int_destroy_raw(double id_d) {
  TynelAtomicIntImpl* a = tynel_reg_aint_get(id_d);
  if (a) a->destroyed = 1;
}

/* AtomicBool */
static double tynel_sync_atomic_bool_new_raw(uint8_t init) {
  TynelAtomicBoolImpl* a = (TynelAtomicBoolImpl*)calloc(1, sizeof(TynelAtomicBoolImpl));
  if (!a) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&a->mu, NULL);
#endif
  a->val = init ? 1 : 0;
  return (double)tynel_reg_abool_add(a);
}

static uint8_t tynel_sync_atomic_bool_load_raw(double id_d) {
  TynelAtomicBoolImpl* a = tynel_reg_abool_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicBool destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
  uint8_t v = a->val;
  pthread_mutex_unlock(&a->mu);
  return v;
#else
  return a->val;
#endif
}

static void tynel_sync_atomic_bool_store_raw(double id_d, uint8_t v) {
  TynelAtomicBoolImpl* a = tynel_reg_abool_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicBool destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
  a->val = v ? 1 : 0;
  pthread_mutex_unlock(&a->mu);
#else
  a->val = v ? 1 : 0;
#endif
}

static uint8_t tynel_sync_atomic_bool_swap_raw(double id_d, uint8_t v) {
  TynelAtomicBoolImpl* a = tynel_reg_abool_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicBool destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
  uint8_t old = a->val;
  a->val = v ? 1 : 0;
  pthread_mutex_unlock(&a->mu);
  return old;
#else
  uint8_t old = a->val;
  a->val = v ? 1 : 0;
  return old;
#endif
}

static uint8_t tynel_sync_atomic_bool_cas_raw(double id_d, uint8_t ov, uint8_t nv) {
  TynelAtomicBoolImpl* a = tynel_reg_abool_get(id_d);
  if (!a || a->destroyed) tynel_throw(tynel_make_std_error("AtomicBool destroyed"));
  uint8_t ok = 0;
  ov = ov ? 1 : 0;
  nv = nv ? 1 : 0;
#ifndef _WIN32
  pthread_mutex_lock(&a->mu);
#endif
  if (a->val == ov) {
    a->val = nv;
    ok = 1;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&a->mu);
#endif
  return ok;
}

static void tynel_sync_atomic_bool_destroy_raw(double id_d) {
  TynelAtomicBoolImpl* a = tynel_reg_abool_get(id_d);
  if (a) a->destroyed = 1;
}

/* Mutex */
static double tynel_sync_mutex_new_raw(void) {
  TynelMutexImpl* m = (TynelMutexImpl*)calloc(1, sizeof(TynelMutexImpl));
  if (!m) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&m->mu, NULL);
#endif
  return (double)tynel_reg_mutex_add(m);
}

static TynelPromise* tynel_sync_mutex_lock_raw(double id_d) {
  TynelMutexImpl* m = tynel_reg_mutex_get(id_d);
  if (!m) return tynel_promise_rejected(0, tynel_make_std_error("invalid Mutex"));
#ifndef _WIN32
  pthread_mutex_lock(&m->mu);
#endif
  if (m->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&m->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_std_error("Mutex destroyed"));
  }
  if (!m->locked) {
    m->locked = 1;
#ifndef _WIN32
    pthread_mutex_unlock(&m->mu);
#endif
    return tynel_promise_resolved(0, NULL);
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  tynel_pqueue_push(&m->head, &m->tail, p, 0);
#ifndef _WIN32
  pthread_mutex_unlock(&m->mu);
#endif
  return p;
}

static uint8_t tynel_sync_mutex_try_lock_raw(double id_d) {
  TynelMutexImpl* m = tynel_reg_mutex_get(id_d);
  if (!m) return 0;
  uint8_t ok = 0;
#ifndef _WIN32
  pthread_mutex_lock(&m->mu);
#endif
  if (!m->destroyed && !m->locked) {
    m->locked = 1;
    ok = 1;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&m->mu);
#endif
  return ok;
}

static void tynel_sync_mutex_unlock_raw(double id_d) {
  TynelMutexImpl* m = tynel_reg_mutex_get(id_d);
  if (!m) tynel_throw(tynel_make_std_error("invalid Mutex"));
#ifndef _WIN32
  pthread_mutex_lock(&m->mu);
#endif
  if (!m->locked) {
#ifndef _WIN32
    pthread_mutex_unlock(&m->mu);
#endif
    tynel_throw(tynel_make_std_error("unlock of unlocked Mutex"));
  }
  TynelPromNode* w = tynel_pqueue_pop(&m->head, &m->tail);
  if (!w) {
    m->locked = 0;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&m->mu);
#endif
  if (w) {
    tynel_promise_settle_resolve(w->p, NULL);
    free(w);
  }
}

static void tynel_sync_mutex_destroy_raw(double id_d) {
  TynelMutexImpl* m = tynel_reg_mutex_get(id_d);
  if (!m) return;
#ifndef _WIN32
  pthread_mutex_lock(&m->mu);
#endif
  m->destroyed = 1;
  m->locked = 0;
  TynelPromNode* list = m->head;
  m->head = m->tail = NULL;
#ifndef _WIN32
  pthread_mutex_unlock(&m->mu);
#endif
  while (list) {
    TynelPromNode* nx = list->next;
    tynel_promise_settle_reject(list->p, tynel_make_std_error("Mutex destroyed"));
    free(list);
    list = nx;
  }
}

/* RWMutex (writer-preferring) */
static double tynel_sync_rwmutex_new_raw(void) {
  TynelRWMutexImpl* rw = (TynelRWMutexImpl*)calloc(1, sizeof(TynelRWMutexImpl));
  if (!rw) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&rw->mu, NULL);
#endif
  return (double)tynel_reg_rwmutex_add(rw);
}

static void tynel_rwmutex_dispatch_locked(TynelRWMutexImpl* rw, TynelPromNode** out_wake) {
  *out_wake = NULL;
  if (rw->writer || rw->readers > 0 || !rw->head) return;
  if (rw->head->kind == 0) {
    /* wake one writer */
    TynelPromNode* w = tynel_pqueue_pop(&rw->head, &rw->tail);
    rw->writer = 1;
    *out_wake = w;
  } else {
    /* wake all contiguous leading readers */
    TynelPromNode* tail = NULL;
    while (rw->head && rw->head->kind == 1) {
      TynelPromNode* r = tynel_pqueue_pop(&rw->head, &rw->tail);
      rw->readers++;
      if (!*out_wake) *out_wake = tail = r;
      else { tail->next = r; tail = r; }
    }
  }
}

static TynelPromise* tynel_sync_rwmutex_rlock_raw(double id_d) {
  TynelRWMutexImpl* rw = tynel_reg_rwmutex_get(id_d);
  if (!rw) return tynel_promise_rejected(0, tynel_make_std_error("invalid RWMutex"));
#ifndef _WIN32
  pthread_mutex_lock(&rw->mu);
#endif
  if (rw->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&rw->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_std_error("RWMutex destroyed"));
  }
  if (!rw->writer && !rw->head) {
    rw->readers++;
#ifndef _WIN32
    pthread_mutex_unlock(&rw->mu);
#endif
    return tynel_promise_resolved(0, NULL);
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  tynel_pqueue_push(&rw->head, &rw->tail, p, 1);
#ifndef _WIN32
  pthread_mutex_unlock(&rw->mu);
#endif
  return p;
}

static uint8_t tynel_sync_rwmutex_try_rlock_raw(double id_d) {
  TynelRWMutexImpl* rw = tynel_reg_rwmutex_get(id_d);
  if (!rw) return 0;
  uint8_t ok = 0;
#ifndef _WIN32
  pthread_mutex_lock(&rw->mu);
#endif
  if (!rw->destroyed && !rw->writer && !rw->head) {
    rw->readers++;
    ok = 1;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&rw->mu);
#endif
  return ok;
}

static void tynel_sync_rwmutex_runlock_raw(double id_d) {
  TynelRWMutexImpl* rw = tynel_reg_rwmutex_get(id_d);
  if (!rw) tynel_throw(tynel_make_std_error("invalid RWMutex"));
#ifndef _WIN32
  pthread_mutex_lock(&rw->mu);
#endif
  if (rw->readers <= 0) {
#ifndef _WIN32
    pthread_mutex_unlock(&rw->mu);
#endif
    tynel_throw(tynel_make_std_error("rUnlock of unlocked RWMutex"));
  }
  rw->readers--;
  TynelPromNode* wake = NULL;
  tynel_rwmutex_dispatch_locked(rw, &wake);
#ifndef _WIN32
  pthread_mutex_unlock(&rw->mu);
#endif
  while (wake) {
    TynelPromNode* nx = wake->next;
    tynel_promise_settle_resolve(wake->p, NULL);
    free(wake);
    wake = nx;
  }
}

static TynelPromise* tynel_sync_rwmutex_lock_raw(double id_d) {
  TynelRWMutexImpl* rw = tynel_reg_rwmutex_get(id_d);
  if (!rw) return tynel_promise_rejected(0, tynel_make_std_error("invalid RWMutex"));
#ifndef _WIN32
  pthread_mutex_lock(&rw->mu);
#endif
  if (rw->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&rw->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_std_error("RWMutex destroyed"));
  }
  if (!rw->writer && rw->readers == 0 && !rw->head) {
    rw->writer = 1;
#ifndef _WIN32
    pthread_mutex_unlock(&rw->mu);
#endif
    return tynel_promise_resolved(0, NULL);
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  tynel_pqueue_push(&rw->head, &rw->tail, p, 0);
#ifndef _WIN32
  pthread_mutex_unlock(&rw->mu);
#endif
  return p;
}

static uint8_t tynel_sync_rwmutex_try_lock_raw(double id_d) {
  TynelRWMutexImpl* rw = tynel_reg_rwmutex_get(id_d);
  if (!rw) return 0;
  uint8_t ok = 0;
#ifndef _WIN32
  pthread_mutex_lock(&rw->mu);
#endif
  if (!rw->destroyed && !rw->writer && rw->readers == 0 && !rw->head) {
    rw->writer = 1;
    ok = 1;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&rw->mu);
#endif
  return ok;
}

static void tynel_sync_rwmutex_unlock_raw(double id_d) {
  TynelRWMutexImpl* rw = tynel_reg_rwmutex_get(id_d);
  if (!rw) tynel_throw(tynel_make_std_error("invalid RWMutex"));
#ifndef _WIN32
  pthread_mutex_lock(&rw->mu);
#endif
  if (!rw->writer) {
#ifndef _WIN32
    pthread_mutex_unlock(&rw->mu);
#endif
    tynel_throw(tynel_make_std_error("unlock of unlocked RWMutex"));
  }
  rw->writer = 0;
  TynelPromNode* wake = NULL;
  tynel_rwmutex_dispatch_locked(rw, &wake);
#ifndef _WIN32
  pthread_mutex_unlock(&rw->mu);
#endif
  while (wake) {
    TynelPromNode* nx = wake->next;
    tynel_promise_settle_resolve(wake->p, NULL);
    free(wake);
    wake = nx;
  }
}

static void tynel_sync_rwmutex_destroy_raw(double id_d) {
  TynelRWMutexImpl* rw = tynel_reg_rwmutex_get(id_d);
  if (!rw) return;
#ifndef _WIN32
  pthread_mutex_lock(&rw->mu);
#endif
  rw->destroyed = 1;
  TynelPromNode* list = rw->head;
  rw->head = rw->tail = NULL;
#ifndef _WIN32
  pthread_mutex_unlock(&rw->mu);
#endif
  while (list) {
    TynelPromNode* nx = list->next;
    tynel_promise_settle_reject(list->p, tynel_make_std_error("RWMutex destroyed"));
    free(list);
    list = nx;
  }
}

/* WaitGroup */
static double tynel_sync_wg_new_raw(void) {
  TynelWaitGroupImpl* wg = (TynelWaitGroupImpl*)calloc(1, sizeof(TynelWaitGroupImpl));
  if (!wg) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&wg->mu, NULL);
#endif
  return (double)tynel_reg_wg_add(wg);
}

static void tynel_sync_wg_add_raw(double id_d, double delta_d) {
  int64_t delta = 0;
  if (!tynel_check_safe_int(delta_d, &delta)) {
    tynel_throw(tynel_make_range_error("WaitGroup delta must be an integer"));
  }
  TynelWaitGroupImpl* wg = tynel_reg_wg_get(id_d);
  if (!wg || wg->destroyed) tynel_throw(tynel_make_std_error("WaitGroup destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&wg->mu);
#endif
  int64_t nc = wg->count + delta;
  if (nc < 0) {
#ifndef _WIN32
    pthread_mutex_unlock(&wg->mu);
#endif
    tynel_throw(tynel_make_range_error("negative WaitGroup counter"));
  }
  wg->count = nc;
  TynelPromNode* wake = NULL;
  if (nc == 0) {
    wake = wg->head;
    wg->head = wg->tail = NULL;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&wg->mu);
#endif
  while (wake) {
    TynelPromNode* nx = wake->next;
    tynel_promise_settle_resolve(wake->p, NULL);
    free(wake);
    wake = nx;
  }
}

static void tynel_sync_wg_done_raw(double id_d) {
  tynel_sync_wg_add_raw(id_d, -1.0);
}

static TynelPromise* tynel_sync_wg_wait_raw(double id_d) {
  TynelWaitGroupImpl* wg = tynel_reg_wg_get(id_d);
  if (!wg) return tynel_promise_rejected(0, tynel_make_std_error("invalid WaitGroup"));
#ifndef _WIN32
  pthread_mutex_lock(&wg->mu);
#endif
  if (wg->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&wg->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_std_error("WaitGroup destroyed"));
  }
  if (wg->count == 0) {
#ifndef _WIN32
    pthread_mutex_unlock(&wg->mu);
#endif
    return tynel_promise_resolved(0, NULL);
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  tynel_pqueue_push(&wg->head, &wg->tail, p, 0);
#ifndef _WIN32
  pthread_mutex_unlock(&wg->mu);
#endif
  return p;
}

static void tynel_sync_wg_destroy_raw(double id_d) {
  TynelWaitGroupImpl* wg = tynel_reg_wg_get(id_d);
  if (!wg) return;
#ifndef _WIN32
  pthread_mutex_lock(&wg->mu);
#endif
  wg->destroyed = 1;
  TynelPromNode* list = wg->head;
  wg->head = wg->tail = NULL;
#ifndef _WIN32
  pthread_mutex_unlock(&wg->mu);
#endif
  while (list) {
    TynelPromNode* nx = list->next;
    tynel_promise_settle_reject(list->p, tynel_make_std_error("WaitGroup destroyed"));
    free(list);
    list = nx;
  }
}

/* Once */
static double tynel_sync_once_new_raw(void) {
  TynelOnceImpl* o = (TynelOnceImpl*)calloc(1, sizeof(TynelOnceImpl));
  if (!o) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&o->mu, NULL);
  pthread_cond_init(&o->cv, NULL);
#endif
  return (double)tynel_reg_once_add(o);
}

static void tynel_sync_once_do_raw(double id_d, TynelClosure fn, void (*invoke)(TynelClosure)) {
  TynelOnceImpl* o = tynel_reg_once_get(id_d);
  if (!o || o->destroyed) tynel_throw(tynel_make_std_error("Once destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&o->mu);
  while (o->running) {
    pthread_cond_wait(&o->cv, &o->mu);
  }
  if (o->done) {
    pthread_mutex_unlock(&o->mu);
    return;
  }
  o->running = 1;
  pthread_mutex_unlock(&o->mu);
#else
  if (o->done) return;
  o->running = 1;
#endif
  TynelError* caught = NULL;
  TynelTryFrame tf;
  tf.prev = tynel_try_top;
  tf.caught = NULL;
  tf.gc_root_top = tynel_gc_root_top;
  tynel_try_top = &tf;
  if (TYNEL_SETJMP(tf.env) == 0) {
    invoke(fn);
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
  } else {
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
    caught = tf.caught;
  }
#ifndef _WIN32
  pthread_mutex_lock(&o->mu);
  o->running = 0;
  o->done = 1;
  pthread_cond_broadcast(&o->cv);
  pthread_mutex_unlock(&o->mu);
#else
  o->running = 0;
  o->done = 1;
#endif
  if (caught) tynel_throw(caught);
}

static uint8_t tynel_sync_once_is_done_raw(double id_d) {
  TynelOnceImpl* o = tynel_reg_once_get(id_d);
  if (!o) return 0;
#ifndef _WIN32
  pthread_mutex_lock(&o->mu);
  uint8_t d = o->done;
  pthread_mutex_unlock(&o->mu);
  return d;
#else
  return o->done;
#endif
}

static void tynel_sync_once_destroy_raw(double id_d) {
  TynelOnceImpl* o = tynel_reg_once_get(id_d);
  if (o) o->destroyed = 1;
}

/* Semaphore */
static double tynel_sync_sem_new_raw(double permits_d) {
  int64_t p = 0;
  if (!tynel_check_safe_int(permits_d, &p) || p < 0) {
    tynel_throw(tynel_make_range_error("Semaphore permits must be a non-negative integer"));
  }
  TynelSemaphoreImpl* s = (TynelSemaphoreImpl*)calloc(1, sizeof(TynelSemaphoreImpl));
  if (!s) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&s->mu, NULL);
#endif
  s->max_permits = p;
  s->avail = p;
  return (double)tynel_reg_sem_add(s);
}

static TynelPromise* tynel_sync_sem_acquire_raw(double id_d, double n_d) {
  int64_t n = 0;
  if (!tynel_check_safe_int(n_d, &n) || n <= 0) {
    return tynel_promise_rejected(0, tynel_make_range_error("Semaphore acquire count must be positive integer"));
  }
  TynelSemaphoreImpl* s = tynel_reg_sem_get(id_d);
  if (!s) return tynel_promise_rejected(0, tynel_make_std_error("invalid Semaphore"));
#ifndef _WIN32
  pthread_mutex_lock(&s->mu);
#endif
  if (s->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&s->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_std_error("Semaphore destroyed"));
  }
  if (n > s->max_permits) {
#ifndef _WIN32
    pthread_mutex_unlock(&s->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_range_error("Semaphore acquire exceeds capacity"));
  }
  if (!s->head && s->avail >= n) {
    s->avail -= n;
#ifndef _WIN32
    pthread_mutex_unlock(&s->mu);
#endif
    return tynel_promise_resolved(0, NULL);
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  tynel_pqueue_push(&s->head, &s->tail, p, (int32_t)n);
#ifndef _WIN32
  pthread_mutex_unlock(&s->mu);
#endif
  return p;
}

static uint8_t tynel_sync_sem_try_acquire_raw(double id_d, double n_d) {
  int64_t n = 0;
  if (!tynel_check_safe_int(n_d, &n) || n <= 0) {
    tynel_throw(tynel_make_range_error("Semaphore tryAcquire count must be positive integer"));
  }
  TynelSemaphoreImpl* s = tynel_reg_sem_get(id_d);
  if (!s) return 0;
  uint8_t ok = 0;
#ifndef _WIN32
  pthread_mutex_lock(&s->mu);
#endif
  if (!s->destroyed && !s->head && s->avail >= n) {
    s->avail -= n;
    ok = 1;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&s->mu);
#endif
  return ok;
}

static void tynel_sync_sem_release_raw(double id_d, double n_d) {
  int64_t n = 0;
  if (!tynel_check_safe_int(n_d, &n) || n <= 0) {
    tynel_throw(tynel_make_range_error("Semaphore release count must be positive integer"));
  }
  TynelSemaphoreImpl* s = tynel_reg_sem_get(id_d);
  if (!s || s->destroyed) tynel_throw(tynel_make_std_error("Semaphore destroyed"));
#ifndef _WIN32
  pthread_mutex_lock(&s->mu);
#endif
  if (s->avail + n > s->max_permits) {
#ifndef _WIN32
    pthread_mutex_unlock(&s->mu);
#endif
    tynel_throw(tynel_make_range_error("Semaphore release exceeds capacity"));
  }
  s->avail += n;
  TynelPromNode* wake = NULL;
  TynelPromNode* wtail = NULL;
  while (s->head && s->avail >= (int64_t)s->head->kind) {
    TynelPromNode* w = tynel_pqueue_pop(&s->head, &s->tail);
    s->avail -= (int64_t)w->kind;
    if (!wake) wake = wtail = w;
    else { wtail->next = w; wtail = w; }
  }
#ifndef _WIN32
  pthread_mutex_unlock(&s->mu);
#endif
  while (wake) {
    TynelPromNode* nx = wake->next;
    tynel_promise_settle_resolve(wake->p, NULL);
    free(wake);
    wake = nx;
  }
}

static double tynel_sync_sem_available_raw(double id_d) {
  TynelSemaphoreImpl* s = tynel_reg_sem_get(id_d);
  if (!s) return 0.0;
#ifndef _WIN32
  pthread_mutex_lock(&s->mu);
  double v = (double)s->avail;
  pthread_mutex_unlock(&s->mu);
  return v;
#else
  return (double)s->avail;
#endif
}

static void tynel_sync_sem_destroy_raw(double id_d) {
  TynelSemaphoreImpl* s = tynel_reg_sem_get(id_d);
  if (!s) return;
#ifndef _WIN32
  pthread_mutex_lock(&s->mu);
#endif
  s->destroyed = 1;
  TynelPromNode* list = s->head;
  s->head = s->tail = NULL;
#ifndef _WIN32
  pthread_mutex_unlock(&s->mu);
#endif
  while (list) {
    TynelPromNode* nx = list->next;
    tynel_promise_settle_reject(list->p, tynel_make_std_error("Semaphore destroyed"));
    free(list);
    list = nx;
  }
}

/* Cond */
static double tynel_sync_cond_new_raw(double mutex_id) {
  TynelCondImpl* c = (TynelCondImpl*)calloc(1, sizeof(TynelCondImpl));
  if (!c) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&c->mu, NULL);
#endif
  c->mutex_id = mutex_id;
  return (double)tynel_reg_cond_add(c);
}

typedef struct TynelCondReacquireArgs {
  double mutex_id;
  TynelPromise* sig_p;
  TynelPromise* out_p;
} TynelCondReacquireArgs;

static void* tynel_cond_reacquire_worker(void* raw) {
  TynelCondReacquireArgs* a = (TynelCondReacquireArgs*)raw;
  double mid = a->mutex_id;
  TynelPromise* sig_p = a->sig_p;
  TynelPromise* out_p = a->out_p;
  free(a);
  tynel_promise_wait_settled(sig_p);
  if (sig_p->state == 2) {
    tynel_promise_settle_reject(out_p, sig_p->err);
    return NULL;
  }
  TynelPromise* lock_p = tynel_sync_mutex_lock_raw(mid);
  tynel_promise_wait_settled(lock_p);
  if (lock_p->state == 2) {
    tynel_promise_settle_reject(out_p, lock_p->err);
  } else {
    tynel_promise_settle_resolve(out_p, NULL);
  }
  return NULL;
}

static TynelPromise* tynel_sync_cond_wait_raw(double id_d) {
  TynelCondImpl* c = tynel_reg_cond_get(id_d);
  if (!c) return tynel_promise_rejected(0, tynel_make_std_error("invalid Cond"));
#ifndef _WIN32
  pthread_mutex_lock(&c->mu);
#endif
  if (c->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&c->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_std_error("Cond destroyed"));
  }
  TynelPromise* sig_p = tynel_promise_new_pending(0);
  tynel_pqueue_push(&c->head, &c->tail, sig_p, 0);
  double mid = c->mutex_id;
#ifndef _WIN32
  pthread_mutex_unlock(&c->mu);
#endif
  /* Release associated Mutex */
  tynel_sync_mutex_unlock_raw(mid);

  TynelPromise* out_p = tynel_promise_new_pending(0);
  TynelCondReacquireArgs* a = (TynelCondReacquireArgs*)malloc(sizeof(TynelCondReacquireArgs));
  if (!a) tynel_data_error();
  a->mutex_id = mid;
  a->sig_p = sig_p;
  a->out_p = out_p;
  tynel_spawn_worker(tynel_cond_reacquire_worker, a);
  return out_p;
}

static void tynel_sync_cond_signal_raw(double id_d) {
  TynelCondImpl* c = tynel_reg_cond_get(id_d);
  if (!c) return;
#ifndef _WIN32
  pthread_mutex_lock(&c->mu);
#endif
  TynelPromNode* w = tynel_pqueue_pop(&c->head, &c->tail);
#ifndef _WIN32
  pthread_mutex_unlock(&c->mu);
#endif
  if (w) {
    tynel_promise_settle_resolve(w->p, NULL);
    free(w);
  }
}

static void tynel_sync_cond_broadcast_raw(double id_d) {
  TynelCondImpl* c = tynel_reg_cond_get(id_d);
  if (!c) return;
#ifndef _WIN32
  pthread_mutex_lock(&c->mu);
#endif
  TynelPromNode* list = c->head;
  c->head = c->tail = NULL;
#ifndef _WIN32
  pthread_mutex_unlock(&c->mu);
#endif
  while (list) {
    TynelPromNode* nx = list->next;
    tynel_promise_settle_resolve(list->p, NULL);
    free(list);
    list = nx;
  }
}

static void tynel_sync_cond_destroy_raw(double id_d) {
  TynelCondImpl* c = tynel_reg_cond_get(id_d);
  if (!c) return;
#ifndef _WIN32
  pthread_mutex_lock(&c->mu);
#endif
  c->destroyed = 1;
  TynelPromNode* list = c->head;
  c->head = c->tail = NULL;
#ifndef _WIN32
  pthread_mutex_unlock(&c->mu);
#endif
  while (list) {
    TynelPromNode* nx = list->next;
    tynel_promise_settle_reject(list->p, tynel_make_std_error("Cond destroyed"));
    free(list);
    list = nx;
  }
}

/* ================================================================== */
/* PART 4: @tynel/sync Channel<T> & Select                            */
/* ================================================================== */

typedef void* (*TynelChanRecvObjMaker)(uint8_t ok, uint8_t closed, void* boxed_val);

typedef struct TynelChanSendWaiter {
  void* val;
  TynelPromise* prom;
  struct TynelChanSendWaiter* next;
} TynelChanSendWaiter;

typedef struct TynelChanRecvWaiter {
  TynelPromise* prom;
  TynelChanRecvObjMaker maker;
  struct TynelChanRecvWaiter* next;
} TynelChanRecvWaiter;

typedef struct TynelChanImpl {
#ifndef _WIN32
  pthread_mutex_t mu;
#endif
  int32_t cap;
  int32_t len;
  int32_t head;
  int32_t tail;
  void** buf;
  uint8_t closed;
  uint8_t destroyed;
  TynelChanSendWaiter* send_head;
  TynelChanSendWaiter* send_tail;
  TynelChanRecvWaiter* recv_head;
  TynelChanRecvWaiter* recv_tail;
} TynelChanImpl;

TYNEL_REG_DECL(chan, TynelChanImpl)

#ifndef _WIN32
static pthread_mutex_t tynel_select_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t tynel_select_cv = PTHREAD_COND_INITIALIZER;
static uint32_t tynel_select_rr = 0;

static void tynel_select_notify(void) {
  pthread_mutex_lock(&tynel_select_mu);
  pthread_cond_broadcast(&tynel_select_cv);
  pthread_mutex_unlock(&tynel_select_mu);
}
#else
static uint32_t tynel_select_rr = 0;
static void tynel_select_notify(void) {}
#endif

static double tynel_sync_chan_new_raw(double cap_d) {
  int64_t cap = 0;
  if (!tynel_check_safe_int(cap_d, &cap) || cap < 0 || cap > 16777216LL) {
    tynel_throw(tynel_make_range_error("Channel capacity must be a non-negative integer"));
  }
  TynelChanImpl* ch = (TynelChanImpl*)calloc(1, sizeof(TynelChanImpl));
  if (!ch) tynel_data_error();
#ifndef _WIN32
  pthread_mutex_init(&ch->mu, NULL);
#endif
  ch->cap = (int32_t)cap;
  if (cap > 0) {
    ch->buf = (void**)tynel_arena_alloc(&tynel_global_arena, (size_t)cap * sizeof(void*));
  }
  return (double)tynel_reg_chan_add(ch);
}

static uint8_t tynel_sync_chan_try_send_raw(double id_d, void* boxed_val) {
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) tynel_throw(tynel_make_std_error("invalid Channel"));
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
#endif
  if (ch->closed || ch->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    tynel_throw(tynel_make_std_error("send on closed channel"));
  }
  /* 1. Direct handoff to waiting receiver */
  if (ch->recv_head) {
    TynelChanRecvWaiter* rw = ch->recv_head;
    ch->recv_head = rw->next;
    if (!ch->recv_head) ch->recv_tail = NULL;
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    void* obj = rw->maker(1, 0, boxed_val);
    tynel_promise_settle_resolve(rw->prom, obj);
    free(rw);
    tynel_select_notify();
    return 1;
  }
  /* 2. Buffer if space available */
  if (ch->len < ch->cap) {
    ch->buf[ch->tail] = boxed_val;
    ch->tail = (ch->tail + 1) % ch->cap;
    ch->len++;
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    tynel_select_notify();
    return 1;
  }
#ifndef _WIN32
  pthread_mutex_unlock(&ch->mu);
#endif
  return 0;
}

static TynelPromise* tynel_sync_chan_send_raw(double id_d, void* boxed_val) {
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) return tynel_promise_rejected(0, tynel_make_std_error("invalid Channel"));
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
#endif
  if (ch->closed || ch->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    return tynel_promise_rejected(0, tynel_make_std_error("send on closed channel"));
  }
  if (ch->recv_head) {
    TynelChanRecvWaiter* rw = ch->recv_head;
    ch->recv_head = rw->next;
    if (!ch->recv_head) ch->recv_tail = NULL;
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    void* obj = rw->maker(1, 0, boxed_val);
    tynel_promise_settle_resolve(rw->prom, obj);
    free(rw);
    tynel_select_notify();
    return tynel_promise_resolved(0, NULL);
  }
  if (ch->len < ch->cap) {
    ch->buf[ch->tail] = boxed_val;
    ch->tail = (ch->tail + 1) % ch->cap;
    ch->len++;
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    tynel_select_notify();
    return tynel_promise_resolved(0, NULL);
  }
  TynelPromise* p = tynel_promise_new_pending(0);
  TynelChanSendWaiter* sw = (TynelChanSendWaiter*)malloc(sizeof(TynelChanSendWaiter));
  if (!sw) tynel_data_error();
  sw->val = boxed_val;
  sw->prom = p;
  sw->next = NULL;
  if (ch->send_tail) { ch->send_tail->next = sw; ch->send_tail = sw; }
  else { ch->send_head = ch->send_tail = sw; }
#ifndef _WIN32
  pthread_mutex_unlock(&ch->mu);
#endif
  tynel_select_notify();
  return p;
}

static uint8_t tynel_sync_chan_try_recv_raw(
    double id_d,
    void** out_val,
    uint8_t* out_ok,
    uint8_t* out_closed) {
  *out_val = NULL;
  *out_ok = 0;
  *out_closed = 0;
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) tynel_throw(tynel_make_std_error("invalid Channel"));
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
#endif
  if (ch->len > 0) {
    void* v = ch->buf[ch->head];
    ch->buf[ch->head] = NULL;
    ch->head = (ch->head + 1) % ch->cap;
    ch->len--;
    TynelChanSendWaiter* sw = ch->send_head;
    if (sw) {
      ch->send_head = sw->next;
      if (!ch->send_head) ch->send_tail = NULL;
      ch->buf[ch->tail] = sw->val;
      ch->tail = (ch->tail + 1) % ch->cap;
      ch->len++;
    }
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    if (sw) {
      tynel_promise_settle_resolve(sw->prom, NULL);
      free(sw);
    }
    tynel_select_notify();
    *out_val = v;
    *out_ok = 1;
    *out_closed = 0;
    return 1;
  }
  if (ch->send_head) {
    /* unbuffered direct handoff */
    TynelChanSendWaiter* sw = ch->send_head;
    ch->send_head = sw->next;
    if (!ch->send_head) ch->send_tail = NULL;
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    *out_val = sw->val;
    *out_ok = 1;
    *out_closed = 0;
    tynel_promise_settle_resolve(sw->prom, NULL);
    free(sw);
    tynel_select_notify();
    return 1;
  }
  if (ch->closed || ch->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    *out_ok = 0;
    *out_closed = 1;
    return 1; /* ready with closed=true */
  }
#ifndef _WIN32
  pthread_mutex_unlock(&ch->mu);
#endif
  return 0; /* not ready */
}

static TynelPromise* tynel_sync_chan_recv_raw(
    uint32_t prom_type,
    double id_d,
    TynelChanRecvObjMaker maker) {
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) return tynel_promise_rejected(prom_type, tynel_make_std_error("invalid Channel"));
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
#endif
  if (ch->len > 0) {
    void* v = ch->buf[ch->head];
    ch->buf[ch->head] = NULL;
    ch->head = (ch->head + 1) % ch->cap;
    ch->len--;
    TynelChanSendWaiter* sw = ch->send_head;
    if (sw) {
      ch->send_head = sw->next;
      if (!ch->send_head) ch->send_tail = NULL;
      ch->buf[ch->tail] = sw->val;
      ch->tail = (ch->tail + 1) % ch->cap;
      ch->len++;
    }
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    if (sw) {
      tynel_promise_settle_resolve(sw->prom, NULL);
      free(sw);
    }
    tynel_select_notify();
    return tynel_promise_resolved(prom_type, maker(1, 0, v));
  }
  if (ch->send_head) {
    TynelChanSendWaiter* sw = ch->send_head;
    ch->send_head = sw->next;
    if (!ch->send_head) ch->send_tail = NULL;
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    void* v = sw->val;
    tynel_promise_settle_resolve(sw->prom, NULL);
    free(sw);
    tynel_select_notify();
    return tynel_promise_resolved(prom_type, maker(1, 0, v));
  }
  if (ch->closed || ch->destroyed) {
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    return tynel_promise_resolved(prom_type, maker(0, 1, NULL));
  }
  TynelPromise* p = tynel_promise_new_pending(prom_type);
  TynelChanRecvWaiter* rw = (TynelChanRecvWaiter*)malloc(sizeof(TynelChanRecvWaiter));
  if (!rw) tynel_data_error();
  rw->prom = p;
  rw->maker = maker;
  rw->next = NULL;
  if (ch->recv_tail) { ch->recv_tail->next = rw; ch->recv_tail = rw; }
  else { ch->recv_head = ch->recv_tail = rw; }
#ifndef _WIN32
  pthread_mutex_unlock(&ch->mu);
#endif
  tynel_select_notify();
  return p;
}

static void tynel_sync_chan_close_raw(double id_d) {
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) return;
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
#endif
  if (ch->closed) {
#ifndef _WIN32
    pthread_mutex_unlock(&ch->mu);
#endif
    return;
  }
  ch->closed = 1;
  TynelChanRecvWaiter* rlist = ch->recv_head;
  ch->recv_head = ch->recv_tail = NULL;
  TynelChanSendWaiter* slist = ch->send_head;
  ch->send_head = ch->send_tail = NULL;
#ifndef _WIN32
  pthread_mutex_unlock(&ch->mu);
#endif
  while (rlist) {
    TynelChanRecvWaiter* nx = rlist->next;
    void* obj = rlist->maker(0, 1, NULL);
    tynel_promise_settle_resolve(rlist->prom, obj);
    free(rlist);
    rlist = nx;
  }
  while (slist) {
    TynelChanSendWaiter* nx = slist->next;
    tynel_promise_settle_reject(slist->prom, tynel_make_std_error("send on closed channel"));
    free(slist);
    slist = nx;
  }
  tynel_select_notify();
}

static void tynel_sync_chan_destroy_raw(double id_d) {
  tynel_sync_chan_close_raw(id_d);
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) return;
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
#endif
  ch->destroyed = 1;
  if (ch->buf && ch->cap > 0) {
    memset(ch->buf, 0, (size_t)ch->cap * sizeof(void*));
  }
  ch->len = 0;
  ch->head = 0;
  ch->tail = 0;
#ifndef _WIN32
  pthread_mutex_unlock(&ch->mu);
#endif
}

static uint8_t tynel_sync_chan_is_closed_raw(double id_d) {
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) return 1;
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
  uint8_t c = ch->closed;
  pthread_mutex_unlock(&ch->mu);
  return c;
#else
  return ch->closed;
#endif
}

static double tynel_sync_chan_len_raw(double id_d) {
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) return 0.0;
#ifndef _WIN32
  pthread_mutex_lock(&ch->mu);
  double l = (double)ch->len;
  pthread_mutex_unlock(&ch->mu);
  return l;
#else
  return (double)ch->len;
#endif
}

static double tynel_sync_chan_cap_raw(double id_d) {
  TynelChanImpl* ch = tynel_reg_chan_get(id_d);
  if (!ch) return 0.0;
  return (double)ch->cap;
}

/* SelectCase */
enum {
  TYNEL_SELECT_RECV = 1,
  TYNEL_SELECT_SEND = 2,
  TYNEL_SELECT_TIMEOUT = 3
};

typedef void (*TynelSelectRecvCallback)(TynelClosure cb, uint8_t ok, uint8_t closed, void* boxed_val);
typedef void (*TynelSelectVoidCallback)(TynelClosure cb);

typedef struct TynelSelectCaseImpl {
  int32_t kind;
  double ch_id;
  void* send_val;
  double timeout_ms;
  TynelClosure cb;
  TynelSelectRecvCallback recv_inv;
  TynelSelectVoidCallback void_inv;
} TynelSelectCaseImpl;

TYNEL_REG_DECL(scase, TynelSelectCaseImpl)

static double tynel_sync_select_recv_raw(double ch_id, TynelClosure cb, TynelSelectRecvCallback inv) {
  TynelSelectCaseImpl* sc = (TynelSelectCaseImpl*)calloc(1, sizeof(TynelSelectCaseImpl));
  if (!sc) tynel_data_error();
  sc->kind = TYNEL_SELECT_RECV;
  sc->ch_id = ch_id;
  sc->cb = cb;
  sc->recv_inv = inv;
  return (double)tynel_reg_scase_add(sc);
}

static double tynel_sync_select_send_raw(double ch_id, void* boxed_val, TynelClosure cb, TynelSelectVoidCallback inv) {
  TynelSelectCaseImpl* sc = (TynelSelectCaseImpl*)calloc(1, sizeof(TynelSelectCaseImpl));
  if (!sc) tynel_data_error();
  sc->kind = TYNEL_SELECT_SEND;
  sc->ch_id = ch_id;
  sc->send_val = boxed_val;
  sc->cb = cb;
  sc->void_inv = inv;
  return (double)tynel_reg_scase_add(sc);
}

static double tynel_sync_select_timeout_raw(double ms, TynelClosure cb, TynelSelectVoidCallback inv) {
  if (!tynel_check_nonneg_ms(ms)) {
    tynel_throw(tynel_make_range_error("selectTimeout duration must be a non-negative finite number"));
  }
  TynelSelectCaseImpl* sc = (TynelSelectCaseImpl*)calloc(1, sizeof(TynelSelectCaseImpl));
  if (!sc) tynel_data_error();
  sc->kind = TYNEL_SELECT_TIMEOUT;
  sc->timeout_ms = ms;
  sc->cb = cb;
  sc->void_inv = inv;
  return (double)tynel_reg_scase_add(sc);
}

static int32_t tynel_select_try_ids(const double* ids, int32_t count) {
  if (count <= 0) return -1;
  uint32_t start = tynel_select_rr++;
  for (int32_t k = 0; k < count; k++) {
    int32_t idx = (int32_t)((start + (uint32_t)k) % (uint32_t)count);
    TynelSelectCaseImpl* sc = tynel_reg_scase_get(ids[idx]);
    if (!sc) continue;
    if (sc->kind == TYNEL_SELECT_RECV) {
      void* val = NULL;
      uint8_t ok = 0, closed = 0;
      if (tynel_sync_chan_try_recv_raw(sc->ch_id, &val, &ok, &closed)) {
        sc->recv_inv(sc->cb, ok, closed, val);
        return idx;
      }
    } else if (sc->kind == TYNEL_SELECT_SEND) {
      if (tynel_sync_chan_try_send_raw(sc->ch_id, sc->send_val)) {
        sc->void_inv(sc->cb);
        return idx;
      }
    } else if (sc->kind == TYNEL_SELECT_TIMEOUT && sc->timeout_ms <= 0.0) {
      sc->void_inv(sc->cb);
      return idx;
    }
  }
  return -1;
}

typedef struct TynelSelectWaitArgs {
  double* ids;
  int32_t count;
  TynelPromise* out;
} TynelSelectWaitArgs;

static void* tynel_box_double_raw(double v) {
  double* p = (double*)tynel_arena_alloc(&tynel_global_arena, sizeof(double));
  *p = v;
  return (void*)p;
}

static void* tynel_select_wait_worker(void* raw) {
  TynelSelectWaitArgs* a = (TynelSelectWaitArgs*)raw;
  double* ids = a->ids;
  int32_t count = a->count;
  TynelPromise* out = a->out;
  free(a);

  int32_t min_to_idx = -1;
  double min_to_ms = -1.0;
  for (int32_t i = 0; i < count; i++) {
    TynelSelectCaseImpl* sc = tynel_reg_scase_get(ids[i]);
    if (sc && sc->kind == TYNEL_SELECT_TIMEOUT) {
      if (min_to_idx < 0 || sc->timeout_ms < min_to_ms) {
        min_to_idx = i;
        min_to_ms = sc->timeout_ms;
      }
    }
  }

#ifndef _WIN32
  struct timespec dl;
  if (min_to_idx >= 0) {
    tynel_abs_deadline_ms(min_to_ms, &dl);
  }
#endif

  TynelTryFrame tf;
  tf.prev = tynel_try_top;
  tf.caught = NULL;
  tf.gc_root_top = tynel_gc_root_top;
  tynel_try_top = &tf;
  if (TYNEL_SETJMP(tf.env) == 0) {
    while (1) {
      int32_t hit = tynel_select_try_ids(ids, count);
      if (hit >= 0) {
        if (tynel_try_top == &tf) tynel_try_top = tf.prev;
        free(ids);
        tynel_promise_settle_resolve(out, tynel_box_double_raw((double)hit));
        return NULL;
      }
#ifndef _WIN32
      pthread_mutex_lock(&tynel_select_mu);
      if (min_to_idx >= 0) {
        int rc = pthread_cond_timedwait(&tynel_select_cv, &tynel_select_mu, &dl);
        pthread_mutex_unlock(&tynel_select_mu);
        if (rc != 0) {
          /* Double-check ready channels before firing timeout */
          int32_t hit2 = tynel_select_try_ids(ids, count);
          if (hit2 >= 0) {
            if (tynel_try_top == &tf) tynel_try_top = tf.prev;
            free(ids);
            tynel_promise_settle_resolve(out, tynel_box_double_raw((double)hit2));
            return NULL;
          }
          TynelSelectCaseImpl* tsc = tynel_reg_scase_get(ids[min_to_idx]);
          if (tsc) tsc->void_inv(tsc->cb);
          if (tynel_try_top == &tf) tynel_try_top = tf.prev;
          free(ids);
          tynel_promise_settle_resolve(out, tynel_box_double_raw((double)min_to_idx));
          return NULL;
        }
      } else {
        struct timespec poll_dl;
        tynel_abs_deadline_ms(5.0, &poll_dl);
        pthread_cond_timedwait(&tynel_select_cv, &tynel_select_mu, &poll_dl);
        pthread_mutex_unlock(&tynel_select_mu);
      }
#else
      break;
#endif
    }
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
  } else {
    if (tynel_try_top == &tf) tynel_try_top = tf.prev;
    free(ids);
    tynel_promise_settle_reject(out, tf.caught ? tf.caught : tynel_make_std_error("select error"));
    return NULL;
  }
  free(ids);
  tynel_promise_settle_reject(out, tynel_make_std_error("empty select"));
  return NULL;
}

static TynelPromise* tynel_sync_select_wait_raw(uint32_t prom_type, const double* ids, int32_t count) {
  if (count <= 0) {
    return tynel_promise_rejected(prom_type, tynel_make_range_error("selectWait requires at least one case"));
  }
  int32_t hit = tynel_select_try_ids(ids, count);
  if (hit >= 0) {
    return tynel_promise_resolved(prom_type, tynel_box_double_raw((double)hit));
  }
  TynelPromise* out = tynel_promise_new_pending(prom_type);
  double* copy = (double*)malloc((size_t)count * sizeof(double));
  if (!copy) tynel_data_error();
  memcpy(copy, ids, (size_t)count * sizeof(double));
  TynelSelectWaitArgs* a = (TynelSelectWaitArgs*)malloc(sizeof(TynelSelectWaitArgs));
  if (!a) tynel_data_error();
  a->ids = copy;
  a->count = count;
  a->out = out;
  tynel_spawn_worker(tynel_select_wait_worker, a);
  return out;
}

#endif /* TYNEL_C99_ASYNC_SYNC_H */
