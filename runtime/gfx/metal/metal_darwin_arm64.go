//go:build darwin && arm64

// Package metal 提供 darwin/arm64 零 cgo（CGO_ENABLED=0）的 Metal 批处理渲染器。
//
// 通过 runtime/platform/darwin/ffi 懒加载 Metal.framework，支持：
//   - Apple Silicon 统一内存零拷贝共享 MTLBuffer；
//   - 按裁剪区合并的单次实例化绘制（Quad + Shadow + Gradient 统一管线）；
//   - 窗口 CAMetalLayer 呈现（Resize 帧支持 presentsWithTransaction 零闪烁同步）；
//   - 离屏 BGRA8Unorm 纹理渲染与像素回读（供 Metal vs CPU 像素级差分回归测试）。
package metal

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/Mahoo12138/tynel/runtime/gfx/raster"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

const (
	mtlPixelFormatR8Unorm               uintptr = 10
	mtlPixelFormatBGRA8Unorm            uintptr = 80
	mtlResourceStorageModeShared        uintptr = 0
	mtlStorageModeShared                uintptr = 0
	mtlTextureUsageShaderRead           uintptr = 1 << 0
	mtlTextureUsageRenderTarget         uintptr = 1 << 2
	mtlLoadActionClear                  uintptr = 2
	mtlStoreActionStore                 uintptr = 1
	mtlPrimitiveTypeTriangleStrip       uintptr = 4
	mtlBlendOperationAdd                uintptr = 0
	mtlBlendFactorOne                   uintptr = 1
	mtlBlendFactorOneMinusSourceAlpha   uintptr = 5
)

var (
	metalInitOnce sync.Once
	metalInitErr  error
	fnCreateDev   uintptr
)

func ensureMetal() error {
	metalInitOnce.Do(func() {
		h, err := ffi.Open("/System/Library/Frameworks/Metal.framework/Metal")
		if err != nil {
			metalInitErr = err
			return
		}
		fnCreateDev, metalInitErr = ffi.Sym(h, "MTLCreateSystemDefaultDevice")
	})
	return metalInitErr
}

const primBufferRingSize = 3

type metalSels struct {
	clsRPD             objc.ID
	renderPassDesc     objc.SEL
	colorAttachments   objc.SEL
	objAtIdx           objc.SEL
	setTexture         objc.SEL
	setLoadAction      objc.SEL
	setStoreAction     objc.SEL
	setClearColor      objc.SEL
	renderCmdEnc       objc.SEL
	setPSO             objc.SEL
	setVertBuf         objc.SEL
	setFragBuf         objc.SEL
	setVertBytes       objc.SEL
	setFragBytes       objc.SEL
	setFragTex         objc.SEL
	setScissor         objc.SEL
	drawPrims          objc.SEL
	endEncoding        objc.SEL
	contents           objc.SEL
	newBufWithLen      objc.SEL
	release            objc.SEL
	setDevice          objc.SEL
	setPixelFormat     objc.SEL
	setFramebufferOnly objc.SEL
	setDrawableSize    objc.SEL
	setPresentsWithTx  objc.SEL
	setMaxDrawables    objc.SEL
	setDisplaySync     objc.SEL
	respondsToSel      objc.SEL
	nextDrawable       objc.SEL
	texture            objc.SEL
	commandBuffer      objc.SEL
	presentDrawable    objc.SEL
	present            objc.SEL
	commit             objc.SEL
	waitUntilScheduled objc.SEL
}

func initMetalSels() metalSels {
	return metalSels{
		clsRPD:             objc.ID(objc.GetClass("MTLRenderPassDescriptor")),
		renderPassDesc:     objc.RegisterSelector("renderPassDescriptor"),
		colorAttachments:   objc.RegisterSelector("colorAttachments"),
		objAtIdx:           objc.RegisterSelector("objectAtIndexedSubscript:"),
		setTexture:         objc.RegisterSelector("setTexture:"),
		setLoadAction:      objc.RegisterSelector("setLoadAction:"),
		setStoreAction:     objc.RegisterSelector("setStoreAction:"),
		setClearColor:      objc.RegisterSelector("setClearColor:"),
		renderCmdEnc:       objc.RegisterSelector("renderCommandEncoderWithDescriptor:"),
		setPSO:             objc.RegisterSelector("setRenderPipelineState:"),
		setVertBuf:         objc.RegisterSelector("setVertexBuffer:offset:atIndex:"),
		setFragBuf:         objc.RegisterSelector("setFragmentBuffer:offset:atIndex:"),
		setVertBytes:       objc.RegisterSelector("setVertexBytes:length:atIndex:"),
		setFragBytes:       objc.RegisterSelector("setFragmentBytes:length:atIndex:"),
		setFragTex:         objc.RegisterSelector("setFragmentTexture:atIndex:"),
		setScissor:         objc.RegisterSelector("setScissorRect:"),
		drawPrims:          objc.RegisterSelector("drawPrimitives:vertexStart:vertexCount:instanceCount:"),
		endEncoding:        objc.RegisterSelector("endEncoding"),
		contents:           objc.RegisterSelector("contents"),
		newBufWithLen:      objc.RegisterSelector("newBufferWithLength:options:"),
		release:            objc.RegisterSelector("release"),
		setDevice:          objc.RegisterSelector("setDevice:"),
		setPixelFormat:     objc.RegisterSelector("setPixelFormat:"),
		setFramebufferOnly: objc.RegisterSelector("setFramebufferOnly:"),
		setDrawableSize:    objc.RegisterSelector("setDrawableSize:"),
		setPresentsWithTx:  objc.RegisterSelector("setPresentsWithTransaction:"),
		setMaxDrawables:    objc.RegisterSelector("setMaximumDrawableCount:"),
		setDisplaySync:     objc.RegisterSelector("setDisplaySyncEnabled:"),
		respondsToSel:      objc.RegisterSelector("respondsToSelector:"),
		nextDrawable:       objc.RegisterSelector("nextDrawable"),
		texture:            objc.RegisterSelector("texture"),
		commandBuffer:      objc.RegisterSelector("commandBuffer"),
		presentDrawable:    objc.RegisterSelector("presentDrawable:"),
		present:            objc.RegisterSelector("present"),
		commit:             objc.RegisterSelector("commit"),
		waitUntilScheduled: objc.RegisterSelector("waitUntilScheduled"),
	}
}

// Renderer 封装一个可复用的 Metal 批处理渲染上下文（三缓冲共享 MTLBuffer + 零分配批处理复用）。
type Renderer struct {
	mu           sync.Mutex
	device       objc.ID
	commandQueue objc.ID
	pipeline     objc.ID
	sels         metalSels

	primBuffers [primBufferRingSize]objc.ID
	primBufCaps [primBufferRingSize]int
	bufSlot     int

	primsBuf   []GpuPrimitive
	batchesBuf []drawBatch
	clipStack  []scissorRect

	configuredLayer objc.ID
	lastPhysW       int
	lastPhysH       int
	lastSyncFlag    bool
	hasSyncFlag     bool

	atlasR8Tex   objc.ID
	atlasR8W     int
	atlasR8H     int
	atlasBGRATex objc.ID
	atlasBGRAW   int
	atlasBGRAH   int
	lastStats    FrameStats
	closed       bool
}

// NewRenderer 创建零 cgo Metal 渲染器并编译内嵌 MSL 管线。
func NewRenderer() (*Renderer, error) {
	if err := ensureMetal(); err != nil {
		return nil, err
	}
	var r *Renderer
	var initErr error
	objc.WithAutoreleasePool(func() {
		dev := objc.ID(ffi.Call0(fnCreateDev))
		if dev == 0 {
			initErr = errors.New("metal: MTLCreateSystemDefaultDevice 返回 nil（无可用 GPU）")
			return
		}
		queue := objc.Send(dev, objc.RegisterSelector("newCommandQueue"))
		if queue == 0 {
			objc.Send(dev, objc.RegisterSelector("release"))
			initErr = errors.New("metal: newCommandQueue 失败")
			return
		}

		// 运行时编译内嵌 MSL Shader 源码
		nsSrc := objc.NSStringFromGo(mslShaderSource)
		var nsErr objc.ID
		lib := objc.Send(dev, objc.RegisterSelector("newLibraryWithSource:options:error:"), uintptr(nsSrc), 0, uintptr(unsafe.Pointer(&nsErr)))
		if lib == 0 {
			msg := "unknown shader compile error"
			if nsErr != 0 {
				desc := objc.Send(nsErr, objc.RegisterSelector("localizedDescription"))
				msg = objc.GoStringFromNSString(desc)
			}
			objc.Send(queue, objc.RegisterSelector("release"))
			objc.Send(dev, objc.RegisterSelector("release"))
			initErr = fmt.Errorf("metal: MSL 编译失败: %s", msg)
			return
		}

		vfn := objc.Send(lib, objc.RegisterSelector("newFunctionWithName:"), uintptr(objc.NSStringFromGo("tynel_prim_vertex")))
		ffn := objc.Send(lib, objc.RegisterSelector("newFunctionWithName:"), uintptr(objc.NSStringFromGo("tynel_prim_fragment")))
		objc.Send(lib, objc.RegisterSelector("release"))
		if vfn == 0 || ffn == 0 {
			if vfn != 0 {
				objc.Send(vfn, objc.RegisterSelector("release"))
			}
			if ffn != 0 {
				objc.Send(ffn, objc.RegisterSelector("release"))
			}
			objc.Send(queue, objc.RegisterSelector("release"))
			objc.Send(dev, objc.RegisterSelector("release"))
			initErr = errors.New("metal: 找不到 tynel_prim_vertex / tynel_prim_fragment 入口函数")
			return
		}

		// 构建 RenderPipelineDescriptor（BGRA8Unorm + 预乘 Alpha SrcOver）
		descCls := objc.GetClass("MTLRenderPipelineDescriptor")
		desc := objc.Send(objc.Send(objc.ID(descCls), objc.RegisterSelector("alloc")), objc.RegisterSelector("init"))
		objc.Send(desc, objc.RegisterSelector("setVertexFunction:"), uintptr(vfn))
		objc.Send(desc, objc.RegisterSelector("setFragmentFunction:"), uintptr(ffn))

		colorAtts := objc.Send(desc, objc.RegisterSelector("colorAttachments"))
		att0 := objc.Send(colorAtts, objc.RegisterSelector("objectAtIndexedSubscript:"), 0)
		objc.Send(att0, objc.RegisterSelector("setPixelFormat:"), mtlPixelFormatBGRA8Unorm)
		objc.Send(att0, objc.RegisterSelector("setBlendingEnabled:"), 1)
		objc.Send(att0, objc.RegisterSelector("setRgbBlendOperation:"), mtlBlendOperationAdd)
		objc.Send(att0, objc.RegisterSelector("setAlphaBlendOperation:"), mtlBlendOperationAdd)
		objc.Send(att0, objc.RegisterSelector("setSourceRGBBlendFactor:"), mtlBlendFactorOne)
		objc.Send(att0, objc.RegisterSelector("setSourceAlphaBlendFactor:"), mtlBlendFactorOne)
		objc.Send(att0, objc.RegisterSelector("setDestinationRGBBlendFactor:"), mtlBlendFactorOneMinusSourceAlpha)
		objc.Send(att0, objc.RegisterSelector("setDestinationAlphaBlendFactor:"), mtlBlendFactorOneMinusSourceAlpha)

		nsErr = 0
		pso := objc.Send(dev, objc.RegisterSelector("newRenderPipelineStateWithDescriptor:error:"), uintptr(desc), uintptr(unsafe.Pointer(&nsErr)))
		objc.Send(desc, objc.RegisterSelector("release"))
		objc.Send(vfn, objc.RegisterSelector("release"))
		objc.Send(ffn, objc.RegisterSelector("release"))
		if pso == 0 {
			msg := "unknown pipeline error"
			if nsErr != 0 {
				msg = objc.GoStringFromNSString(objc.Send(nsErr, objc.RegisterSelector("localizedDescription")))
			}
			objc.Send(queue, objc.RegisterSelector("release"))
			objc.Send(dev, objc.RegisterSelector("release"))
			initErr = fmt.Errorf("metal: 创建渲染管线失败: %s", msg)
			return
		}

		r = &Renderer{
			device:       dev,
			commandQueue: queue,
			pipeline:     pso,
			sels:         initMetalSels(),
			primsBuf:     make([]GpuPrimitive, 0, 2048),
			batchesBuf:   make([]drawBatch, 0, 32),
			clipStack:    make([]scissorRect, 0, 16),
		}
	})
	if initErr != nil {
		return nil, initErr
	}
	return r, nil
}

// DeviceName 返回当前 Metal GPU 设备名称。
func (r *Renderer) DeviceName() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.device == 0 {
		return ""
	}
	var name string
	objc.WithAutoreleasePool(func() {
		name = objc.GoStringFromNSString(objc.Send(r.device, objc.RegisterSelector("name")))
	})
	return name
}

// LastStats 返回最近一帧批处理渲染统计。
func (r *Renderer) LastStats() FrameStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastStats
}

// Close 释放 Metal 渲染器持有的 GPU 对象。
func (r *Renderer) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	objc.WithAutoreleasePool(func() {
		rel := r.sels.release
		if rel == 0 {
			rel = objc.RegisterSelector("release")
		}
		if r.atlasR8Tex != 0 {
			objc.Send(r.atlasR8Tex, rel)
			r.atlasR8Tex = 0
		}
		if r.atlasBGRATex != 0 {
			objc.Send(r.atlasBGRATex, rel)
			r.atlasBGRATex = 0
		}
		for i := range r.primBuffers {
			if r.primBuffers[i] != 0 {
				objc.Send(r.primBuffers[i], rel)
				r.primBuffers[i] = 0
				r.primBufCaps[i] = 0
			}
		}
		if r.pipeline != 0 {
			objc.Send(r.pipeline, rel)
			r.pipeline = 0
		}
		if r.commandQueue != 0 {
			objc.Send(r.commandQueue, rel)
			r.commandQueue = 0
		}
		if r.device != 0 {
			objc.Send(r.device, rel)
			r.device = 0
		}
	})
}

// SyncAtlas 将 CPU 侧字形图集的脏区增量上传至 Metal R8Unorm / BGRA8Unorm 纹理。
func (r *Renderer) SyncAtlas(atlases *atlas.Set) error {
	if atlases == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.device == 0 {
		return errors.New("metal: 渲染器已关闭")
	}
	var syncErr error
	objc.WithAutoreleasePool(func() {
		if atlases.R8 != nil {
			syncErr = r.syncSingleAtlas(atlases.R8, mtlPixelFormatR8Unorm, &r.atlasR8Tex, &r.atlasR8W, &r.atlasR8H)
		}
		if syncErr == nil && atlases.BGRA8 != nil {
			syncErr = r.syncSingleAtlas(atlases.BGRA8, mtlPixelFormatBGRA8Unorm, &r.atlasBGRATex, &r.atlasBGRAW, &r.atlasBGRAH)
		}
	})
	return syncErr
}

func (r *Renderer) syncSingleAtlas(a *atlas.Atlas, pixelFmt uintptr, texSlot *objc.ID, curW, curH *int) error {
	w, h := a.Size()
	if w <= 0 || h <= 0 {
		return nil
	}
	needFullUpload := false
	if *texSlot == 0 || *curW != w || *curH != h {
		tdCls := objc.GetClass("MTLTextureDescriptor")
		td := objc.Send(
			objc.ID(tdCls),
			objc.RegisterSelector("texture2DDescriptorWithPixelFormat:width:height:mipmapped:"),
			pixelFmt,
			uintptr(w),
			uintptr(h),
			0,
		)
		objc.Send(td, objc.RegisterSelector("setUsage:"), mtlTextureUsageShaderRead)
		objc.Send(td, objc.RegisterSelector("setStorageMode:"), mtlStorageModeShared)
		tex := objc.Send(r.device, objc.RegisterSelector("newTextureWithDescriptor:"), uintptr(td))
		if tex == 0 {
			return errors.New("metal: 创建字形图集纹理失败")
		}
		if *texSlot != 0 {
			objc.Send(*texSlot, r.sels.release)
		}
		*texSlot = tex
		*curW = w
		*curH = h
		needFullUpload = true
	}

	dirty := a.TakeDirty()
	if !needFullUpload && !dirty.Valid {
		return nil
	}
	if needFullUpload {
		dirty = atlas.DirtyRect{X0: 0, Y0: 0, X1: w, Y1: h, Valid: true}
	}
	bpp := 1
	if a.Format() == atlas.FormatBGRA8 {
		bpp = 4
	}
	pixels := a.Pixels()
	rw := dirty.X1 - dirty.X0
	rh := dirty.Y1 - dirty.Y0
	if rw <= 0 || rh <= 0 || len(pixels) == 0 {
		return nil
	}
	startOff := (dirty.Y0*w + dirty.X0) * bpp
	type mtlRegion struct {
		OX, OY, OZ uint64
		W, H, D    uint64
	}
	reg := mtlRegion{
		OX: uint64(dirty.X0), OY: uint64(dirty.Y0), OZ: 0,
		W: uint64(rw), H: uint64(rh), D: 1,
	}
	objc.Send(
		*texSlot,
		objc.RegisterSelector("replaceRegion:mipmapLevel:withBytes:bytesPerRow:"),
		uintptr(unsafe.Pointer(&reg)),
		0,
		uintptr(unsafe.Pointer(&pixels[startOff])),
		uintptr(w*bpp),
	)
	return nil
}

func (r *Renderer) ensurePrimBuffer(slot, byteLen int) (objc.ID, error) {
	if byteLen < 4096 {
		byteLen = 4096
	}
	if r.primBuffers[slot] != 0 && r.primBufCaps[slot] >= byteLen {
		return r.primBuffers[slot], nil
	}
	newCap := r.primBufCaps[slot] * 2
	if newCap < byteLen {
		newCap = byteLen
	}
	buf := objc.Send(r.device, r.sels.newBufWithLen, uintptr(newCap), mtlResourceStorageModeShared)
	if buf == 0 {
		return 0, fmt.Errorf("metal: 分配共享缓冲 (%d 字节) 失败", newCap)
	}
	if r.primBuffers[slot] != 0 {
		objc.Send(r.primBuffers[slot], r.sels.release)
	}
	r.primBuffers[slot] = buf
	r.primBufCaps[slot] = newCap
	return buf, nil
}

func (r *Renderer) encodePreparedPass(
	cmdBuf, targetTex objc.ID,
	clearColor scene.RGBA,
	prims []GpuPrimitive,
	batches []drawBatch,
	physW, physH int,
	scale float32,
) (int, int, error) {
	var activeBuf objc.ID
	if len(prims) > 0 {
		slot := r.bufSlot
		r.bufSlot = (r.bufSlot + 1) % primBufferRingSize
		needBytes := len(prims) * int(unsafe.Sizeof(GpuPrimitive{}))
		buf, err := r.ensurePrimBuffer(slot, needBytes)
		if err != nil {
			return 0, 0, err
		}
		dstPtr := objc.Send(buf, r.sels.contents)
		if dstPtr == 0 {
			return 0, 0, errors.New("metal: 共享缓冲 contents 为 nil")
		}
		srcBytes := unsafe.Slice((*byte)(unsafe.Pointer(&prims[0])), needBytes)
		dstBytes := unsafe.Slice((*byte)(unsafe.Pointer(dstPtr)), needBytes)
		copy(dstBytes, srcBytes)
		activeBuf = buf
	}

	rpd := objc.Send(r.sels.clsRPD, r.sels.renderPassDesc)
	att0 := objc.Send(objc.Send(rpd, r.sels.colorAttachments), r.sels.objAtIdx, 0)
	objc.Send(att0, r.sels.setTexture, uintptr(targetTex))
	objc.Send(att0, r.sels.setLoadAction, mtlLoadActionClear)
	objc.Send(att0, r.sels.setStoreAction, mtlStoreActionStore)

	cr, cg, cb, ca := clearColor.Components()
	setClearColor(att0, r.sels.setClearColor, float64(cr*ca), float64(cg*ca), float64(cb*ca), float64(ca))

	enc := objc.Send(cmdBuf, r.sels.renderCmdEnc, uintptr(rpd))
	if enc == 0 {
		return 0, 0, errors.New("metal: renderCommandEncoderWithDescriptor 返回 nil")
	}

	if len(batches) > 0 && activeBuf != 0 {
		objc.Send(enc, r.sels.setPSO, uintptr(r.pipeline))
		objc.Send(enc, r.sels.setVertBuf, uintptr(activeBuf), 0, 0)
		objc.Send(enc, r.sels.setFragBuf, uintptr(activeBuf), 0, 0)

		uniforms := FrameUniforms{
			ViewportW: float32(physW),
			ViewportH: float32(physH),
			Scale:     scale,
		}
		objc.Send(enc, r.sels.setVertBytes, uintptr(unsafe.Pointer(&uniforms)), unsafe.Sizeof(uniforms), 1)
		objc.Send(enc, r.sels.setFragBytes, uintptr(unsafe.Pointer(&uniforms)), unsafe.Sizeof(uniforms), 1)
		if r.atlasR8Tex != 0 {
			objc.Send(enc, r.sels.setFragTex, uintptr(r.atlasR8Tex), 0)
		}
		if r.atlasBGRATex != 0 {
			objc.Send(enc, r.sels.setFragTex, uintptr(r.atlasBGRATex), 1)
		}

		for i := range batches {
			scRect := batches[i].scissor
			setScissorRect(enc, r.sels.setScissor, &scRect)
			baseIdx := uint32(batches[i].start)
			objc.Send(enc, r.sels.setVertBytes, uintptr(unsafe.Pointer(&baseIdx)), 4, 2)
			objc.Send(enc, r.sels.drawPrims, mtlPrimitiveTypeTriangleStrip, 0, 4, uintptr(batches[i].count))
		}
	}

	objc.Send(enc, r.sels.endEncoding)
	return len(batches), len(prims), nil
}

func (r *Renderer) encodePass(cmdBuf, targetTex objc.ID, sc *scene.Scene, physW, physH int, scale float32) (int, int, error) {
	r.primsBuf, r.batchesBuf, r.clipStack = buildBatchesInto(sc, physW, physH, scale, r.primsBuf, r.batchesBuf, r.clipStack)
	return r.encodePreparedPass(cmdBuf, targetTex, sc.ClearColor, r.primsBuf, r.batchesBuf, physW, physH, scale)
}

func (r *Renderer) configureLayerLocked(layer objc.ID, physW, physH int, syncTransaction bool) {
	if r.configuredLayer != layer {
		objc.Send(layer, r.sels.setDevice, uintptr(r.device))
		objc.Send(layer, r.sels.setPixelFormat, mtlPixelFormatBGRA8Unorm)
		objc.Send(layer, r.sels.setFramebufferOnly, 1)
		if objc.SendBool(layer, r.sels.respondsToSel, uintptr(r.sels.setMaxDrawables)) {
			objc.Send(layer, r.sels.setMaxDrawables, primBufferRingSize)
		}
		if objc.SendBool(layer, r.sels.respondsToSel, uintptr(r.sels.setDisplaySync)) {
			objc.Send(layer, r.sels.setDisplaySync, 1)
		}
		r.configuredLayer = layer
		r.lastPhysW = 0
		r.lastPhysH = 0
		r.hasSyncFlag = false
	}
	if r.lastPhysW != physW || r.lastPhysH != physH {
		objc.SendWithSize(layer, r.sels.setDrawableSize, objc.CGSize{
			Width:  float64(physW),
			Height: float64(physH),
		})
		r.lastPhysW = physW
		r.lastPhysH = physH
	}
	if !r.hasSyncFlag || r.lastSyncFlag != syncTransaction {
		var syncFlag uintptr
		if syncTransaction {
			syncFlag = 1
		}
		objc.Send(layer, r.sels.setPresentsWithTx, syncFlag)
		r.lastSyncFlag = syncTransaction
		r.hasSyncFlag = true
	}
}

// PresentDisplayList 直接从二进制 Display List 零中间分配解码并呈递到 CAMetalLayer。
func (r *Renderer) PresentDisplayList(layerPtr uintptr, data []byte, physW, physH int, scale float32, syncTransaction bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("metal: 渲染器已关闭")
	}
	if layerPtr == 0 {
		return errors.New("metal: 无效的 CAMetalLayer 句柄")
	}
	if physW <= 0 || physH <= 0 {
		return nil
	}
	decodeStart := time.Now()
	clearColor, prims, batches, clips, err := buildBatchesFromDisplayList(
		data, physW, physH, scale, r.primsBuf, r.batchesBuf, r.clipStack,
	)
	r.primsBuf = prims
	r.batchesBuf = batches
	r.clipStack = clips
	if err != nil {
		return err
	}
	decodeDur := time.Since(decodeStart)

	var renderErr error
	var drawableDur, encodeDur time.Duration
	var nilDrawable bool
	poolStart := time.Now()
	objc.WithAutoreleasePool(func() {
		layer := objc.ID(layerPtr)
		r.configureLayerLocked(layer, physW, physH, syncTransaction)

		// nextDrawable 在 displaySyncEnabled=YES 时自动对齐硬件 60Hz/120Hz VSync 节拍；
		// 将耗时统计拆分为 decode + encode，避免将 VSync 等待时间混入 FRAME 渲染耗时。
		drawableStart := time.Now()
		drawable := objc.Send(layer, r.sels.nextDrawable)
		drawableDur = time.Since(drawableStart)
		if drawable == 0 {
			// 窗口最小化或被遮挡无法获取 drawable 时短暂让出 CPU，避免空转
			nilDrawable = true
			time.Sleep(8 * time.Millisecond)
			return
		}
		encodeStart := time.Now()
		tex := objc.Send(drawable, r.sels.texture)
		if tex == 0 {
			return
		}
		cmdBuf := objc.Send(r.commandQueue, r.sels.commandBuffer)
		if cmdBuf == 0 {
			renderErr = errors.New("metal: commandBuffer 返回 nil")
			return
		}
		draws, insts, err := r.encodePreparedPass(cmdBuf, tex, clearColor, r.primsBuf, r.batchesBuf, physW, physH, scale)
		if err != nil {
			renderErr = err
			return
		}
		if syncTransaction {
			objc.Send(cmdBuf, r.sels.commit)
			objc.Send(cmdBuf, r.sels.waitUntilScheduled)
			objc.Send(drawable, r.sels.present)
		} else {
			objc.Send(cmdBuf, r.sels.presentDrawable, uintptr(drawable))
			objc.Send(cmdBuf, r.sels.commit)
		}
		encodeDur = time.Since(encodeStart)
		r.lastStats = FrameStats{
			DrawCalls:     draws,
			InstanceCount: insts,
			FrameTimeUs:   (decodeDur + encodeDur).Microseconds(),
		}
	})
	poolOverhead := time.Since(poolStart) - drawableDur - encodeDur
	if poolOverhead < 0 {
		poolOverhead = 0
	}
	recordMetalTrace(decodeDur, drawableDur, encodeDur, poolOverhead, nilDrawable)
	return renderErr
}

// PresentToLayer 将 Scene 渲染到原生 CAMetalLayer；若 syncTransaction 为 true（live resize 帧），
// 则等待命令调度后再同步呈递，消除窗口缩放时的闪烁与拉伸残影。
func (r *Renderer) PresentToLayer(layerPtr uintptr, sc *scene.Scene, physW, physH int, scale float32, syncTransaction bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("metal: 渲染器已关闭")
	}
	if layerPtr == 0 {
		return errors.New("metal: 无效的 CAMetalLayer 句柄")
	}
	if physW <= 0 || physH <= 0 {
		return nil
	}
	start := time.Now()
	var renderErr error
	objc.WithAutoreleasePool(func() {
		layer := objc.ID(layerPtr)
		r.configureLayerLocked(layer, physW, physH, syncTransaction)

		drawable := objc.Send(layer, r.sels.nextDrawable)
		if drawable == 0 {
			return
		}
		tex := objc.Send(drawable, r.sels.texture)
		if tex == 0 {
			return
		}
		cmdBuf := objc.Send(r.commandQueue, r.sels.commandBuffer)
		if cmdBuf == 0 {
			renderErr = errors.New("metal: commandBuffer 返回 nil")
			return
		}
		draws, insts, err := r.encodePass(cmdBuf, tex, sc, physW, physH, scale)
		if err != nil {
			renderErr = err
			return
		}
		if syncTransaction {
			objc.Send(cmdBuf, r.sels.commit)
			objc.Send(cmdBuf, r.sels.waitUntilScheduled)
			objc.Send(drawable, r.sels.present)
		} else {
			objc.Send(cmdBuf, r.sels.presentDrawable, uintptr(drawable))
			objc.Send(cmdBuf, r.sels.commit)
		}
		r.lastStats = FrameStats{
			DrawCalls:     draws,
			InstanceCount: insts,
			FrameTimeUs:   time.Since(start).Microseconds(),
		}
	})
	return renderErr
}

// RenderOffscreen 将 Scene 渲染到离屏 BGRA8Unorm 共享纹理并回读像素（用于自动化差分与基准测试）。
func (r *Renderer) RenderOffscreen(sc *scene.Scene, physW, physH int, scale float32) (*raster.Image, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, errors.New("metal: 渲染器已关闭")
	}
	if physW <= 0 || physH <= 0 {
		return raster.NewImage(physW, physH, scale), nil
	}
	if scale <= 0 {
		scale = 1
	}

	start := time.Now()
	img := raster.NewImage(physW, physH, scale)
	var renderErr error
	objc.WithAutoreleasePool(func() {
		tdCls := objc.GetClass("MTLTextureDescriptor")
		td := objc.Send(
			objc.ID(tdCls),
			objc.RegisterSelector("texture2DDescriptorWithPixelFormat:width:height:mipmapped:"),
			mtlPixelFormatBGRA8Unorm,
			uintptr(physW),
			uintptr(physH),
			0,
		)
		objc.Send(td, objc.RegisterSelector("setUsage:"), mtlTextureUsageRenderTarget|mtlTextureUsageShaderRead)
		objc.Send(td, objc.RegisterSelector("setStorageMode:"), mtlStorageModeShared)

		tex := objc.Send(r.device, objc.RegisterSelector("newTextureWithDescriptor:"), uintptr(td))
		if tex == 0 {
			renderErr = errors.New("metal: 创建离屏纹理失败")
			return
		}
		defer objc.Send(tex, objc.RegisterSelector("release"))

		cmdBuf := objc.Send(r.commandQueue, objc.RegisterSelector("commandBuffer"))
		if cmdBuf == 0 {
			renderErr = errors.New("metal: commandBuffer 返回 nil")
			return
		}
		draws, insts, err := r.encodePass(cmdBuf, tex, sc, physW, physH, scale)
		if err != nil {
			renderErr = err
			return
		}
		objc.Send(cmdBuf, objc.RegisterSelector("commit"))
		objc.Send(cmdBuf, objc.RegisterSelector("waitUntilCompleted"))

		type mtlRegion struct {
			OX, OY, OZ uint64
			W, H, D    uint64
		}
		reg := mtlRegion{W: uint64(physW), H: uint64(physH), D: 1}
		objc.Send(
			tex,
			objc.RegisterSelector("getBytes:bytesPerRow:fromRegion:mipmapLevel:"),
			uintptr(unsafe.Pointer(&img.Pixels[0])),
			uintptr(physW*4),
			uintptr(unsafe.Pointer(&reg)),
			0,
		)
		r.lastStats = FrameStats{
			DrawCalls:     draws,
			InstanceCount: insts,
			FrameTimeUs:   time.Since(start).Microseconds(),
		}
	})
	if renderErr != nil {
		return nil, renderErr
	}
	return img, nil
}

// setClearColor 通过 AAPCS64 HFA（d0..d3）调用 [MTLRenderPassColorAttachmentDescriptor setClearColor:]。
func setClearColor(att objc.ID, sel objc.SEL, r, g, b, a float64) {
	var f ffi.CallFrame
	f.Fn = objc.MsgSendAddr()
	f.X[0] = uintptr(att)
	f.X[1] = uintptr(sel)
	f.D[0] = ffi.Float64Bits(r)
	f.D[1] = ffi.Float64Bits(g)
	f.D[2] = ffi.Float64Bits(b)
	f.D[3] = ffi.Float64Bits(a)
	ffi.Call(&f)
}

// setScissorRect 通过 AAPCS64 >16B 结构体间接指针规则调用 [MTLRenderCommandEncoder setScissorRect:]。
func setScissorRect(enc objc.ID, sel objc.SEL, rect *scissorRect) {
	objc.Send(enc, sel, uintptr(unsafe.Pointer(rect)))
}

var (
	metalTraceOnce       sync.Once
	metalTraceOn         bool
	metalTraceMu         sync.Mutex
	metalTraceWinStart   time.Time
	metalTraceFrames     int
	metalTraceNilDraws   int
	metalTraceDecodeUs   int64
	metalTraceDrawableUs int64
	metalTraceEncodeUs   int64
	metalTracePoolUs     int64
)

func recordMetalTrace(decodeDur, drawableDur, encodeDur, poolDur time.Duration, nilDrawable bool) {
	metalTraceOnce.Do(func() {
		metalTraceOn = os.Getenv("TYNEL_PERF_TRACE") == "1"
	})
	if !metalTraceOn {
		return
	}
	metalTraceMu.Lock()
	defer metalTraceMu.Unlock()
	now := time.Now()
	if metalTraceWinStart.IsZero() {
		metalTraceWinStart = now
	}
	metalTraceFrames++
	if nilDrawable {
		metalTraceNilDraws++
	}
	metalTraceDecodeUs += decodeDur.Microseconds()
	metalTraceDrawableUs += drawableDur.Microseconds()
	metalTraceEncodeUs += encodeDur.Microseconds()
	metalTracePoolUs += poolDur.Microseconds()
	if el := now.Sub(metalTraceWinStart); el >= time.Second {
		n := float64(max(1, metalTraceFrames))
		fmt.Fprintf(os.Stderr, "[perf:metal] frames=%d fps=%.1f nilDraw=%d avgDecode=%.2fms avgNextDrawable=%.2fms avgEncode=%.2fms avgPool=%.2fms\n",
			metalTraceFrames, float64(metalTraceFrames)/el.Seconds(), metalTraceNilDraws,
			float64(metalTraceDecodeUs)/n/1000.0,
			float64(metalTraceDrawableUs)/n/1000.0,
			float64(metalTraceEncodeUs)/n/1000.0,
			float64(metalTracePoolUs)/n/1000.0)
		metalTraceWinStart = now
		metalTraceFrames = 0
		metalTraceNilDraws = 0
		metalTraceDecodeUs = 0
		metalTraceDrawableUs = 0
		metalTraceEncodeUs = 0
		metalTracePoolUs = 0
	}
}
