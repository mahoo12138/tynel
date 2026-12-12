// Package gfx 提供 @tynel/gfx 标准库的运行时桥接层，
// 在 darwin/arm64 上默认启用零 cgo Metal 批处理渲染器，并支持 TYNEL_GFX=cpu 或无 GPU 环境自动回退至 CPU 参考光栅器。
package gfx

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/gfx/metal"
	"github.com/Mahoo12138/tynel/runtime/gfx/raster"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
)

type rendererEntry struct {
	mu      sync.Mutex
	backend string // "metal" or "cpu"
	mtl     *metal.Renderer
	stats   metal.FrameStats
}

type layerSnapshot struct {
	entry   *rendererEntry
	dlBytes []byte
	physW   int
	physH   int
	seq     uint64
}

type liveResizeWaiter struct {
	targetW int
	targetH int
	waiting bool
}

var (
	mu                sync.Mutex
	liveResizeCond    = sync.NewCond(&mu)
	nextID            atomic.Int64
	renderers         = map[int64]*rendererEntry{}
	lastSceneByLayer  = map[uintptr]*layerSnapshot{}
	liveResizeWaiters = map[uintptr]*liveResizeWaiter{}
)

func init() {
	platform.RegisterLiveResizeHook(liveResizeRepaint)
}

func saveLayerSnapshotLocked(layerPtr uintptr, entry *rendererEntry, dl []byte, physW, physH int) {
	snap := lastSceneByLayer[layerPtr]
	if snap == nil {
		snap = &layerSnapshot{}
		lastSceneByLayer[layerPtr] = snap
	}
	snap.entry = entry
	snap.physW = physW
	snap.physH = physH
	snap.seq++
	if cap(snap.dlBytes) < len(dl) {
		snap.dlBytes = make([]byte, len(dl))
	} else {
		snap.dlBytes = snap.dlBytes[:len(dl)]
	}
	copy(snap.dlBytes, dl)
}

func liveResizeRepaint(layerPtr uintptr, physW, physH int, scale float32) {
	mu.Lock()
	snap := lastSceneByLayer[layerPtr]
	if snap == nil || snap.entry == nil {
		mu.Unlock()
		return
	}
	// 如果尚未收到匹配新物理尺寸的响应式布局帧，在主线程短暂等待后台 Tynel 重排协程提交新帧（上限 24ms）
	if snap.physW != physW || snap.physH != physH {
		waiter := liveResizeWaiters[layerPtr]
		if waiter == nil {
			waiter = &liveResizeWaiter{}
			liveResizeWaiters[layerPtr] = waiter
		}
		waiter.targetW = physW
		waiter.targetH = physH
		waiter.waiting = true
		timer := time.AfterFunc(24*time.Millisecond, func() {
			mu.Lock()
			liveResizeCond.Broadcast()
			mu.Unlock()
		})
		deadline := time.Now().Add(24 * time.Millisecond)
		for {
			cur := lastSceneByLayer[layerPtr]
			if cur != nil && cur.physW == physW && cur.physH == physH {
				snap = cur
				break
			}
			if !time.Now().Before(deadline) {
				if cur != nil {
					snap = cur
				}
				break
			}
			liveResizeCond.Wait()
		}
		timer.Stop()
		waiter.waiting = false
	}
	entry := snap.entry
	dlCopy := append([]byte(nil), snap.dlBytes...)
	mu.Unlock()

	if entry == nil || len(dlCopy) == 0 {
		return
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.mtl != nil {
		_ = entry.mtl.SyncAtlas(atlas.DefaultSet())
		if err := entry.mtl.PresentDisplayList(layerPtr, dlCopy, physW, physH, scale, true); err == nil {
			entry.stats = entry.mtl.LastStats()
		}
	}
}

// GfxCreateRenderer 创建图形渲染器句柄（默认优先 Metal，不可用或 TYNEL_GFX=cpu 时回退 CPU 参考光栅器）。
func GfxCreateRenderer() int64 {
	entry := &rendererEntry{backend: "cpu"}
	if os.Getenv("TYNEL_GFX") != "cpu" {
		if mr, err := metal.NewRenderer(); err == nil {
			entry.backend = "metal"
			entry.mtl = mr
		}
	}
	id := nextID.Add(1)
	mu.Lock()
	renderers[id] = entry
	mu.Unlock()
	return id
}

func getRenderer(id int64) *rendererEntry {
	mu.Lock()
	defer mu.Unlock()
	return renderers[id]
}

// GfxDestroyRenderer 销毁渲染器句柄并释放底层 Metal/GPU 资源。
func GfxDestroyRenderer(id int64) {
	mu.Lock()
	entry, ok := renderers[id]
	if ok {
		delete(renderers, id)
		for k, snap := range lastSceneByLayer {
			if snap != nil && snap.entry == entry {
				delete(lastSceneByLayer, k)
			}
		}
	}
	mu.Unlock()
	if !ok || entry == nil {
		return
	}
	entry.mu.Lock()
	if entry.mtl != nil {
		entry.mtl.Close()
		entry.mtl = nil
	}
	entry.mu.Unlock()
}

// GfxRendererBackend 返回指定渲染器实例当前使用的后端名称（"metal" 或 "cpu"）。
func GfxRendererBackend(id int64) string {
	entry := getRenderer(id)
	if entry == nil {
		return ""
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return entry.backend
}

// GfxPresentLayer 解码 Display List 并向原生 CAMetalLayer 呈递一帧。
func GfxPresentLayer(id, layerPtr int64, displayList *rtbytes.Buffer, physW, physH, scale float64, syncTransaction bool) bool {
	entry := getRenderer(id)
	if entry == nil || displayList == nil {
		return false
	}
	data := displayList.Data()
	w, h := int(physW), int(physH)
	sc32 := float32(scale)
	if sc32 <= 0 {
		sc32 = 1
	}

	// 若主线程正阻塞在 AppKit windowDidResize: 的 CATransaction 内等待最新重排帧，
	// 直接交付最新 Display List 字节并唤醒主线程同步呈递，避免跨线程争抢 CAMetalLayer drawable。
	if syncTransaction && layerPtr != 0 {
		mu.Lock()
		waiter := liveResizeWaiters[uintptr(layerPtr)]
		if waiter != nil && waiter.waiting {
			saveLayerSnapshotLocked(uintptr(layerPtr), entry, data, w, h)
			liveResizeCond.Broadcast()
			mu.Unlock()
			return true
		}
		mu.Unlock()
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.mtl != nil && layerPtr != 0 {
		trace := gfxPerfTrace()
		var tEnter, tSync, tPresent time.Time
		if trace {
			tEnter = time.Now()
		}
		_ = entry.mtl.SyncAtlas(atlas.DefaultSet())
		if trace {
			tSync = time.Now()
		}
		if err := entry.mtl.PresentDisplayList(uintptr(layerPtr), data, w, h, sc32, syncTransaction); err != nil {
			return false
		}
		if trace {
			tPresent = time.Now()
		}
		entry.stats = entry.mtl.LastStats()
		mu.Lock()
		saveLayerSnapshotLocked(uintptr(layerPtr), entry, data, w, h)
		liveResizeCond.Broadcast()
		mu.Unlock()
		if trace {
			recordGfxTrace(tEnter, tSync, tPresent, time.Now())
		}
		return true
	}
	// CPU 回退路径（无头测试环境或 TYNEL_GFX=cpu）
	sc, err := scene.Decode(data)
	if err != nil {
		return false
	}
	start := time.Now()
	_ = raster.RenderWithAtlas(sc, w, h, sc32, atlas.DefaultSet())
	entry.stats = metal.FrameStats{
		DrawCalls:     1,
		InstanceCount: countRenderableCommands(sc),
		FrameTimeUs:   time.Since(start).Microseconds(),
	}
	return true
}

// GfxRenderOffscreen 解码 Display List 并离屏光栅化为 BGRA8Unorm 字节缓冲（len = physW * physH * 4）。
func GfxRenderOffscreen(id int64, displayList *rtbytes.Buffer, physW, physH, scale float64) *rtbytes.Buffer {
	entry := getRenderer(id)
	if entry == nil || displayList == nil {
		return rtbytes.FromSlice(nil)
	}
	sc, err := scene.Decode(displayList.Data())
	if err != nil {
		return rtbytes.FromSlice(nil)
	}
	w, h := int(physW), int(physH)
	sc32 := float32(scale)
	if sc32 <= 0 {
		sc32 = 1
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.mtl != nil {
		_ = entry.mtl.SyncAtlas(atlas.DefaultSet())
		img, err := entry.mtl.RenderOffscreen(sc, w, h, sc32)
		if err == nil && img != nil {
			entry.stats = entry.mtl.LastStats()
			return rtbytes.FromSlice(img.Pixels)
		}
	}
	start := time.Now()
	img := raster.RenderWithAtlas(sc, w, h, sc32, atlas.DefaultSet())
	entry.stats = metal.FrameStats{
		DrawCalls:     1,
		InstanceCount: countRenderableCommands(sc),
		FrameTimeUs:   time.Since(start).Microseconds(),
	}
	return rtbytes.FromSlice(img.Pixels)
}

// GfxLastDrawCallCount 返回最近一帧提交的合并 DrawCall 次数。
func GfxLastDrawCallCount(id int64) int64 {
	entry := getRenderer(id)
	if entry == nil {
		return 0
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return int64(entry.stats.DrawCalls)
}

// GfxLastInstanceCount 返回最近一帧提交的图元实例总数。
func GfxLastInstanceCount(id int64) int64 {
	entry := getRenderer(id)
	if entry == nil {
		return 0
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return int64(entry.stats.InstanceCount)
}

// GfxLastFrameTimeUs 返回最近一帧渲染耗时（微秒）。
func GfxLastFrameTimeUs(id int64) int64 {
	entry := getRenderer(id)
	if entry == nil {
		return 0
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return entry.stats.FrameTimeUs
}

// GfxPackRgba 将 4 个 [0, 255] 通道值打包为 Display List 使用的 0xRRGGBBAA 整数。
func GfxPackRgba(r, g, b, a float64) int64 {
	clamp := func(v float64) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return int64(scene.PackRGBA(clamp(r), clamp(g), clamp(b), clamp(a)))
}

func countRenderableCommands(sc *scene.Scene) int {
	n := 0
	for _, c := range sc.Commands {
		if c.Op == scene.OpQuad || c.Op == scene.OpShadow || c.Op == scene.OpGradient || c.Op == scene.OpGlyphRun {
			n++
		}
	}
	return n
}

var (
	gfxTraceOnce      sync.Once
	gfxTraceOn        bool
	gfxTraceMu        sync.Mutex
	gfxTraceWinStart  time.Time
	gfxTraceLastEnd   time.Time
	gfxTraceFrames    int
	gfxTraceGapUs     int64
	gfxTraceSyncUs    int64
	gfxTracePresentUs int64
	gfxTraceSnapUs    int64
)

func gfxPerfTrace() bool {
	gfxTraceOnce.Do(func() {
		gfxTraceOn = os.Getenv("TYNEL_PERF_TRACE") == "1"
	})
	return gfxTraceOn
}

func recordGfxTrace(tEnter, tSync, tPresent, tEnd time.Time) {
	gfxTraceMu.Lock()
	defer gfxTraceMu.Unlock()
	if gfxTraceWinStart.IsZero() {
		gfxTraceWinStart = tEnter
	}
	if !gfxTraceLastEnd.IsZero() {
		gfxTraceGapUs += tEnter.Sub(gfxTraceLastEnd).Microseconds()
	}
	gfxTraceLastEnd = tEnd
	gfxTraceFrames++
	gfxTraceSyncUs += tSync.Sub(tEnter).Microseconds()
	gfxTracePresentUs += tPresent.Sub(tSync).Microseconds()
	gfxTraceSnapUs += tEnd.Sub(tPresent).Microseconds()
	if el := tEnd.Sub(gfxTraceWinStart); el >= time.Second {
		n := float64(max(1, gfxTraceFrames))
		fmt.Fprintf(os.Stderr, "[perf:gfx] frames=%d fps=%.1f avgGap=%.2fms avgSync=%.2fms avgPresent=%.2fms avgSnap=%.2fms\n",
			gfxTraceFrames, float64(gfxTraceFrames)/el.Seconds(),
			float64(gfxTraceGapUs)/n/1000.0,
			float64(gfxTraceSyncUs)/n/1000.0,
			float64(gfxTracePresentUs)/n/1000.0,
			float64(gfxTraceSnapUs)/n/1000.0)
		gfxTraceWinStart = tEnd
		gfxTraceFrames = 0
		gfxTraceGapUs = 0
		gfxTraceSyncUs = 0
		gfxTracePresentUs = 0
		gfxTraceSnapUs = 0
	}
}
