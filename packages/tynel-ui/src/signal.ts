// MyGo 1.0 / SolidJS 2 风格细粒度响应式图（零 any、零 as、Views Run Once）
import type { List, Map, Set } from "@tynel/collections";
import {
  listNew, listLen, listGet, listPush, listClear,
  mapNew, mapSet, mapDelete, mapValues,
  setNew, setAdd, setClear
} from "@tynel/collections";

export type DisposeFn = () => void;
export type EqualsFn<T> = (a: T, b: T) => boolean;

export class Computation {
  id: number;
  fn: () => void;
  disposed: boolean;
  sources: List<DepSet>;
  trackIdx: number;
  depsChanged: boolean;
  ownerChildren: List<Computation>;
  cleanups: List<DisposeFn>;

  constructor(id: number, fn: () => void) {
    this.id = id;
    this.fn = fn;
    this.disposed = false;
    this.sources = listNew<DepSet>();
    this.trackIdx = 0;
    this.depsChanged = false;
    this.ownerChildren = listNew<Computation>();
    this.cleanups = listNew<DisposeFn>();
  }
}

export class DepSet {
  subs: Map<number, Computation>;
  snapshot: Computation[];
  snapshotDirty: boolean;

  constructor() {
    this.subs = mapNew<number, Computation>();
    this.snapshot = [];
    this.snapshotDirty = false;
  }

  addSub(comp: Computation): void {
    mapSet(this.subs, comp.id, comp);
    this.snapshotDirty = true;
  }

  removeSub(compId: number): void {
    mapDelete(this.subs, compId);
    this.snapshotDirty = true;
  }

  track(): void {
    const active = _rt.currentObserver;
    if (active === undefined || active.disposed) {
      return;
    }
    if (!active.depsChanged) {
      const idx = active.trackIdx;
      if (idx < listLen(active.sources) && listGet(active.sources, idx) === this) {
        active.trackIdx = idx + 1;
        return;
      }
      active.depsChanged = true;
      trimComputationSources(active, idx);
    }
    this.addSub(active);
    listPush(active.sources, this);
    active.trackIdx = listLen(active.sources);
  }

  notify(): void {
    if (this.snapshotDirty) {
      this.snapshot = mapValues(this.subs);
      this.snapshotDirty = false;
    }
    const snapshot = this.snapshot;
    const n = snapshot.length;
    for (let i = 0; i < n; i = i + 1) {
      const comp = snapshot[i];
      if (!comp.disposed) {
        scheduleComputation(comp);
      }
    }
  }
}

class ReactiveRuntime {
  nextId: number;
  currentObserver: Computation | undefined;
  currentOwner: Computation | undefined;
  batchDepth: number;
  flushing: boolean;
  pending: List<Computation>;
  pendingIds: Set<number>;
  waveBuf: List<Computation>;

  constructor() {
    this.nextId = 1;
    this.currentObserver = undefined;
    this.currentOwner = undefined;
    this.batchDepth = 0;
    this.flushing = false;
    this.pending = listNew<Computation>();
    this.pendingIds = setNew<number>();
    this.waveBuf = listNew<Computation>();
  }
}

const _rt = new ReactiveRuntime();

function hasSourceBefore(sources: List<DepSet>, limit: number, target: DepSet): boolean {
  for (let i = 0; i < limit; i = i + 1) {
    if (listGet(sources, i) === target) {
      return true;
    }
  }
  return false;
}

function trimComputationSources(comp: Computation, keepLen: number): void {
  const srcLen = listLen(comp.sources);
  if (keepLen >= srcLen) {
    return;
  }
  for (let i = keepLen; i < srcLen; i = i + 1) {
    const dep = listGet(comp.sources, i);
    if (!hasSourceBefore(comp.sources, keepLen, dep)) {
      dep.removeSub(comp.id);
    }
  }
  if (keepLen === 0) {
    listClear(comp.sources);
    return;
  }
  const kept = listNew<DepSet>();
  for (let i = 0; i < keepLen; i = i + 1) {
    listPush(kept, listGet(comp.sources, i));
  }
  comp.sources = kept;
}

function cleanupChildrenAndHooks(comp: Computation): void {
  const childLen = listLen(comp.ownerChildren);
  if (childLen > 0) {
    for (let i = 0; i < childLen; i = i + 1) {
      disposeComputation(listGet(comp.ownerChildren, i));
    }
    listClear(comp.ownerChildren);
  }

  const clLen = listLen(comp.cleanups);
  if (clLen > 0) {
    for (let i = 0; i < clLen; i = i + 1) {
      const cb = listGet(comp.cleanups, i);
      cb();
    }
    listClear(comp.cleanups);
  }
}

function cleanupComputation(comp: Computation): void {
  const srcLen = listLen(comp.sources);
  if (srcLen > 0) {
    for (let i = 0; i < srcLen; i = i + 1) {
      const dep = listGet(comp.sources, i);
      dep.removeSub(comp.id);
    }
    listClear(comp.sources);
  }
  cleanupChildrenAndHooks(comp);
}

function disposeComputation(comp: Computation): void {
  if (comp.disposed) {
    return;
  }
  comp.disposed = true;
  cleanupComputation(comp);
}

function runComputation(comp: Computation): void {
  if (comp.disposed) {
    return;
  }
  cleanupChildrenAndHooks(comp);
  comp.trackIdx = 0;
  comp.depsChanged = false;
  const prevObserver = _rt.currentObserver;
  const prevOwner = _rt.currentOwner;
  _rt.currentObserver = comp;
  _rt.currentOwner = comp;
  try {
    const runFn = comp.fn;
    runFn();
  } finally {
    _rt.currentObserver = prevObserver;
    _rt.currentOwner = prevOwner;
    if (!comp.disposed && comp.trackIdx < listLen(comp.sources)) {
      trimComputationSources(comp, comp.trackIdx);
    }
  }
}

function initTrackedValue<T>(comp: Computation, compute: () => T): T {
  comp.trackIdx = 0;
  comp.depsChanged = false;
  const prevObserver = _rt.currentObserver;
  const prevOwner = _rt.currentOwner;
  _rt.currentObserver = comp;
  _rt.currentOwner = comp;
  try {
    return compute();
  } finally {
    _rt.currentObserver = prevObserver;
    _rt.currentOwner = prevOwner;
  }
}

function scheduleComputation(comp: Computation): void {
  if (comp.disposed) {
    return;
  }
  if (setAdd(_rt.pendingIds, comp.id)) {
    listPush(_rt.pending, comp);
  }
  if (_rt.batchDepth === 0 && !_rt.flushing) {
    flushPending();
  }
}

function flushPending(): void {
  if (_rt.flushing) {
    return;
  }
  _rt.flushing = true;
  try {
    while (listLen(_rt.pending) > 0) {
      const wave = _rt.pending;
      _rt.pending = _rt.waveBuf;
      _rt.waveBuf = wave;
      listClear(_rt.pending);
      setClear(_rt.pendingIds);

      const count = listLen(wave);
      for (let i = 0; i < count; i = i + 1) {
        const comp = listGet(wave, i);
        if (!comp.disposed) {
          runComputation(comp);
        }
      }
      listClear(wave);
    }
  } finally {
    _rt.flushing = false;
  }
}

function neverEqual<T>(_a: T, _b: T): boolean {
  return false;
}

export class Signal<T> {
  _value: T;
  _dep: DepSet;
  _equals: EqualsFn<T>;

  constructor(initial: T, equals: EqualsFn<T>) {
    this._value = initial;
    this._dep = new DepSet();
    this._equals = equals;
  }

  get(): T {
    this._dep.track();
    return this._value;
  }

  peek(): T {
    return this._value;
  }

  set(next: T): void {
    const eq = this._equals;
    if (eq(this._value, next)) {
      return;
    }
    this._value = next;
    this._dep.notify();
  }

  update(fn: (prev: T) => T): void {
    this.set(fn(this._value));
  }
}

export function createSignal<T>(initial: T): Signal<T> {
  return new Signal<T>(initial, (_a: T, _b: T) => false);
}

export function createSignalWithEq<T>(initial: T, equals: EqualsFn<T>): Signal<T> {
  return new Signal<T>(initial, equals);
}

export function createNumberSignal(initial: number): Signal<number> {
  return new Signal<number>(initial, (a, b) => a === b);
}

export function createStringSignal(initial: string): Signal<string> {
  return new Signal<string>(initial, (a, b) => a === b);
}

export function createBoolSignal(initial: boolean): Signal<boolean> {
  return new Signal<boolean>(initial, (a, b) => a === b);
}

export class Memo<T> {
  _value: T;
  _dep: DepSet;
  _comp: Computation;
  _equals: EqualsFn<T>;

  constructor(compute: () => T, equals: EqualsFn<T>) {
    this._dep = new DepSet();
    this._equals = equals;
    const id = _rt.nextId;
    _rt.nextId = _rt.nextId + 1;
    const self = this;
    const comp = new Computation(id, () => {
      const next = compute();
      const eq = self._equals;
      if (eq(self._value, next)) {
        return;
      }
      self._value = next;
      self._dep.notify();
    });
    this._comp = comp;
    if (_rt.currentOwner !== undefined) {
      listPush(_rt.currentOwner.ownerChildren, comp);
    }
    this._value = initTrackedValue<T>(comp, compute);
  }

  get(): T {
    this._dep.track();
    return this._value;
  }

  peek(): T {
    return this._value;
  }

  dispose(): void {
    disposeComputation(this._comp);
  }
}

export function createMemo<T>(compute: () => T): Memo<T> {
  return new Memo<T>(compute, (_a: T, _b: T) => false);
}

export function createMemoWithEq<T>(compute: () => T, equals: EqualsFn<T>): Memo<T> {
  return new Memo<T>(compute, equals);
}

export function createNumberMemo(compute: () => number): Memo<number> {
  return new Memo<number>(compute, (a, b) => a === b);
}

export function createStringMemo(compute: () => string): Memo<string> {
  return new Memo<string>(compute, (a, b) => a === b);
}

export function createBoolMemo(compute: () => boolean): Memo<boolean> {
  return new Memo<boolean>(compute, (a, b) => a === b);
}

export class EffectHandle {
  _comp: Computation;

  constructor(comp: Computation) {
    this._comp = comp;
  }

  dispose(): void {
    disposeComputation(this._comp);
  }
}

export function createEffect(fn: () => void): EffectHandle {
  const id = _rt.nextId;
  _rt.nextId = _rt.nextId + 1;
  const comp = new Computation(id, fn);
  if (_rt.currentOwner !== undefined) {
    listPush(_rt.currentOwner.ownerChildren, comp);
  }
  runComputation(comp);
  return new EffectHandle(comp);
}

export function onCleanup(fn: DisposeFn): void {
  if (_rt.currentOwner !== undefined && !_rt.currentOwner.disposed) {
    listPush(_rt.currentOwner.cleanups, fn);
  }
}

export function batch(fn: () => void): void {
  _rt.batchDepth = _rt.batchDepth + 1;
  try {
    fn();
  } finally {
    _rt.batchDepth = _rt.batchDepth - 1;
    if (_rt.batchDepth === 0) {
      flushPending();
    }
  }
}

export function untrack<T>(fn: () => T): T {
  const prev = _rt.currentObserver;
  _rt.currentObserver = undefined;
  try {
    return fn();
  } finally {
    _rt.currentObserver = prev;
  }
}

export function createRoot<T>(fn: (dispose: DisposeFn) => T): T {
  const id = _rt.nextId;
  _rt.nextId = _rt.nextId + 1;
  const owner = new Computation(id, () => {});
  const prevOwner = _rt.currentOwner;
  const prevObserver = _rt.currentObserver;
  _rt.currentOwner = owner;
  _rt.currentObserver = undefined;
  const dispose: DisposeFn = () => {
    disposeComputation(owner);
  };
  try {
    return fn(dispose);
  } finally {
    _rt.currentOwner = prevOwner;
    _rt.currentObserver = prevObserver;
  }
}

export function createRootVoid(fn: (dispose: DisposeFn) => void): void {
  const id = _rt.nextId;
  _rt.nextId = _rt.nextId + 1;
  const owner = new Computation(id, () => {});
  const prevOwner = _rt.currentOwner;
  const prevObserver = _rt.currentObserver;
  _rt.currentOwner = owner;
  _rt.currentObserver = undefined;
  const dispose: DisposeFn = () => {
    disposeComputation(owner);
  };
  try {
    fn(dispose);
  } finally {
    _rt.currentOwner = prevOwner;
    _rt.currentObserver = prevObserver;
  }
}
