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

// Renderer 封装一个可复用的 Metal 批处理渲染上下文。
type Renderer struct {
	mu           sync.Mutex
	device       objc.ID
	commandQueue objc.ID
	pipeline     objc.ID
	primBuffer   objc.ID
	primBufCap   int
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
		rel := objc.RegisterSelector("release")
		if r.atlasR8Tex != 0 {
			objc.Send(r.atlasR8Tex, rel)
			r.atlasR8Tex = 0
		}
		if r.atlasBGRATex != 0 {
			objc.Send(r.atlasBGRATex, rel)
			r.atlasBGRATex = 0
		}
		if r.primBuffer != 0 {
			objc.Send(r.primBuffer, rel)
			r.primBuffer = 0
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
			objc.Send(*texSlot, objc.RegisterSelector("release"))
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

func (r *Renderer) ensurePrimBuffer(byteLen int) error {
	if byteLen < 4096 {
		byteLen = 4096
	}
	if r.primBuffer != 0 && r.primBufCap >= byteLen {
		return nil
	}
	newCap := r.primBufCap * 2
	if newCap < byteLen {
		newCap = byteLen
	}
	buf := objc.Send(r.device, objc.RegisterSelector("newBufferWithLength:options:"), uintptr(newCap), mtlResourceStorageModeShared)
	if buf == 0 {
		return fmt.Errorf("metal: 分配共享缓冲 (%d 字节) 失败", newCap)
	}
	if r.primBuffer != 0 {
		objc.Send(r.primBuffer, objc.RegisterSelector("release"))
	}
	r.primBuffer = buf
	r.primBufCap = newCap
	return nil
}

func (r *Renderer) encodePass(cmdBuf, targetTex objc.ID, sc *scene.Scene, physW, physH int, scale float32) (int, int, error) {
	prims, batches := buildBatches(sc, physW, physH, scale)
	if len(prims) > 0 {
		needBytes := len(prims) * int(unsafe.Sizeof(GpuPrimitive{}))
		if err := r.ensurePrimBuffer(needBytes); err != nil {
			return 0, 0, err
		}
		dstPtr := objc.Send(r.primBuffer, objc.RegisterSelector("contents"))
		if dstPtr == 0 {
			return 0, 0, errors.New("metal: 共享缓冲 contents 为 nil")
		}
		srcBytes := unsafe.Slice((*byte)(unsafe.Pointer(&prims[0])), needBytes)
		dstBytes := unsafe.Slice((*byte)(unsafe.Pointer(dstPtr)), needBytes)
		copy(dstBytes, srcBytes)
	}

	rpdCls := objc.GetClass("MTLRenderPassDescriptor")
	rpd := objc.Send(objc.ID(rpdCls), objc.RegisterSelector("renderPassDescriptor"))
	att0 := objc.Send(objc.Send(rpd, objc.RegisterSelector("colorAttachments")), objc.RegisterSelector("objectAtIndexedSubscript:"), 0)
	objc.Send(att0, objc.RegisterSelector("setTexture:"), uintptr(targetTex))
	objc.Send(att0, objc.RegisterSelector("setLoadAction:"), mtlLoadActionClear)
	objc.Send(att0, objc.RegisterSelector("setStoreAction:"), mtlStoreActionStore)

	cr, cg, cb, ca := sc.ClearColor.Components()
	setClearColor(att0, float64(cr*ca), float64(cg*ca), float64(cb*ca), float64(ca))

	enc := objc.Send(cmdBuf, objc.RegisterSelector("renderCommandEncoderWithDescriptor:"), uintptr(rpd))
	if enc == 0 {
		return 0, 0, errors.New("metal: renderCommandEncoderWithDescriptor 返回 nil")
	}

	if len(batches) > 0 {
		objc.Send(enc, objc.RegisterSelector("setRenderPipelineState:"), uintptr(r.pipeline))
		objc.Send(enc, objc.RegisterSelector("setVertexBuffer:offset:atIndex:"), uintptr(r.primBuffer), 0, 0)
		objc.Send(enc, objc.RegisterSelector("setFragmentBuffer:offset:atIndex:"), uintptr(r.primBuffer), 0, 0)

		uniforms := FrameUniforms{
			ViewportW: float32(physW),
			ViewportH: float32(physH),
			Scale:     scale,
		}
		objc.Send(enc, objc.RegisterSelector("setVertexBytes:length:atIndex:"), uintptr(unsafe.Pointer(&uniforms)), unsafe.Sizeof(uniforms), 1)
		objc.Send(enc, objc.RegisterSelector("setFragmentBytes:length:atIndex:"), uintptr(unsafe.Pointer(&uniforms)), unsafe.Sizeof(uniforms), 1)
		if r.atlasR8Tex != 0 {
			objc.Send(enc, objc.RegisterSelector("setFragmentTexture:atIndex:"), uintptr(r.atlasR8Tex), 0)
		}
		if r.atlasBGRATex != 0 {
			objc.Send(enc, objc.RegisterSelector("setFragmentTexture:atIndex:"), uintptr(r.atlasBGRATex), 1)
		}

		selScissor := objc.RegisterSelector("setScissorRect:")
		selVertBytes := objc.RegisterSelector("setVertexBytes:length:atIndex:")
		selDraw := objc.RegisterSelector("drawPrimitives:vertexStart:vertexCount:instanceCount:")

		for _, b := range batches {
			scRect := b.scissor
			setScissorRect(enc, selScissor, &scRect)
			baseIdx := uint32(b.start)
			objc.Send(enc, selVertBytes, uintptr(unsafe.Pointer(&baseIdx)), 4, 2)
			objc.Send(enc, selDraw, mtlPrimitiveTypeTriangleStrip, 0, 4, uintptr(b.count))
		}
	}

	objc.Send(enc, objc.RegisterSelector("endEncoding"))
	return len(batches), len(prims), nil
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
		objc.Send(layer, objc.RegisterSelector("setDevice:"), uintptr(r.device))
		objc.Send(layer, objc.RegisterSelector("setPixelFormat:"), mtlPixelFormatBGRA8Unorm)
		objc.Send(layer, objc.RegisterSelector("setFramebufferOnly:"), 1)
		objc.SendWithSize(layer, objc.RegisterSelector("setDrawableSize:"), objc.CGSize{
			Width:  float64(physW),
			Height: float64(physH),
		})
		var syncFlag uintptr
		if syncTransaction {
			syncFlag = 1
		}
		objc.Send(layer, objc.RegisterSelector("setPresentsWithTransaction:"), syncFlag)

		drawable := objc.Send(layer, objc.RegisterSelector("nextDrawable"))
		if drawable == 0 {
			return
		}
		tex := objc.Send(drawable, objc.RegisterSelector("texture"))
		if tex == 0 {
			return
		}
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
		if syncTransaction {
			objc.Send(cmdBuf, objc.RegisterSelector("commit"))
			objc.Send(cmdBuf, objc.RegisterSelector("waitUntilScheduled"))
			objc.Send(drawable, objc.RegisterSelector("present"))
		} else {
			objc.Send(cmdBuf, objc.RegisterSelector("presentDrawable:"), uintptr(drawable))
			objc.Send(cmdBuf, objc.RegisterSelector("commit"))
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
func setClearColor(att objc.ID, r, g, b, a float64) {
	var f ffi.CallFrame
	f.Fn = objc.MsgSendAddr()
	f.X[0] = uintptr(att)
	f.X[1] = uintptr(objc.RegisterSelector("setClearColor:"))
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
