package metal

import (
	"encoding/binary"
	"fmt"
	"math"
	"unsafe"

	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
)

const (
	primKindQuad      uint32 = 0
	primKindShadow    uint32 = 1
	primKindGradient  uint32 = 2
	primKindGlyphR8   uint32 = 3
	primKindGlyphBGRA uint32 = 4
)

// GpuPrimitive 与 MSL 中的 struct GpuPrimitive 严格 16 字节对齐、逐字段匹配（总计 96 字节）。
type GpuPrimitive struct {
	Bounds [4]float32 // x, y, w, h (逻辑坐标；Shadow 已包含 spread)
	Color0 [4]float32 // bgColor / shadowColor / startColor (非预乘 0..1)
	Color1 [4]float32 // borderColor / endColor (非预乘 0..1)
	Radii  [4]float32 // tl, tr, br, bl
	Params [4]float32 // Quad:(borderWidth, cornerStyle, 0, 0) / Shadow:(blurRadius, 0, 0, 0) / Gradient:(angleRad, kind, 0, 0)
	Kind   uint32     // 0=Quad, 1=Shadow, 2=Gradient, 3=GlyphR8, 4=GlyphBGRA
	Pad0   uint32
	Pad1   uint32
	Pad2   uint32
}

// FrameUniforms 与 MSL 中的 struct FrameUniforms 严格匹配（16 字节）。
type FrameUniforms struct {
	ViewportW float32 // 物理像素宽
	ViewportH float32 // 物理像素高
	Scale     float32 // backingScaleFactor
	Pad       float32
}

// 断言结构体布局大小编译期对齐。
var (
	_ [1]struct{} = [1]struct{}{}
	_             = func() bool {
		if unsafe.Sizeof(GpuPrimitive{}) != 96 {
			panic("GpuPrimitive size mismatch")
		}
		if unsafe.Sizeof(FrameUniforms{}) != 16 {
			panic("FrameUniforms size mismatch")
		}
		return true
	}()
)

// FrameStats 记录最近一帧批处理渲染统计。
type FrameStats struct {
	DrawCalls     int
	InstanceCount int
	FrameTimeUs   int64
}

type scissorRect struct {
	X, Y, W, H uint64
}

type drawBatch struct {
	scissor scissorRect
	start   int
	count   int
}

// buildBatches 将 Scene 命令流展平为连续的 GpuPrimitive 数组与按裁剪区合并的实例化批次。
func buildBatches(sc *scene.Scene, physW, physH int, scale float32) ([]GpuPrimitive, []drawBatch) {
	prims, batches, _ := buildBatchesInto(sc, physW, physH, scale, nil, nil, nil)
	return prims, batches
}

// buildBatchesInto 复用调用方提供的切片缓冲构建批处理，消除每帧 Go 堆分配。
func buildBatchesInto(
	sc *scene.Scene,
	physW, physH int,
	scale float32,
	prims []GpuPrimitive,
	batches []drawBatch,
	clipStack []scissorRect,
) ([]GpuPrimitive, []drawBatch, []scissorRect) {
	prims = prims[:0]
	batches = batches[:0]
	clipStack = clipStack[:0]
	if sc == nil || len(sc.Commands) == 0 || physW <= 0 || physH <= 0 {
		return prims, batches, clipStack
	}
	if scale <= 0 {
		scale = 1
	}

	full := scissorRect{0, 0, uint64(physW), uint64(physH)}
	clipStack = append(clipStack, full)
	cur := full

	for _, cmd := range sc.Commands {
		switch cmd.Op {
		case scene.OpPushClip:
			next := intersectScissor(cur, rectToScissor(cmd.Clip, scale, physW, physH))
			clipStack = append(clipStack, next)
			cur = next
		case scene.OpPopClip:
			if len(clipStack) > 1 {
				clipStack = clipStack[:len(clipStack)-1]
				cur = clipStack[len(clipStack)-1]
			}
		case scene.OpQuad:
			q := cmd.Quad
			if q.Bounds.W <= 0 || q.Bounds.H <= 0 || cur.W == 0 || cur.H == 0 {
				continue
			}
			r0, g0, b0, a0 := q.BgColor.Components()
			r1, g1, b1, a1 := q.BorderColor.Components()
			idx := len(prims)
			prims = append(prims, GpuPrimitive{
				Bounds: [4]float32{q.Bounds.X, q.Bounds.Y, q.Bounds.W, q.Bounds.H},
				Color0: [4]float32{r0, g0, b0, a0},
				Color1: [4]float32{r1, g1, b1, a1},
				Radii:  [4]float32{q.Radii.TL, q.Radii.TR, q.Radii.BR, q.Radii.BL},
				Params: [4]float32{q.BorderWidth, float32(q.CornerStyle), 0, 0},
				Kind:   primKindQuad,
			})
			if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
				batches[len(batches)-1].count++
			} else {
				batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
			}
		case scene.OpShadow:
			s := cmd.Shadow
			w := s.Bounds.W + 2*s.Spread
			h := s.Bounds.H + 2*s.Spread
			if w <= 0 || h <= 0 || cur.W == 0 || cur.H == 0 {
				continue
			}
			r0, g0, b0, a0 := s.Color.Components()
			idx := len(prims)
			prims = append(prims, GpuPrimitive{
				Bounds: [4]float32{s.Bounds.X - s.Spread, s.Bounds.Y - s.Spread, w, h},
				Color0: [4]float32{r0, g0, b0, a0},
				Radii:  [4]float32{s.Radii.TL, s.Radii.TR, s.Radii.BR, s.Radii.BL},
				Params: [4]float32{s.BlurRadius, 0, 0, 0},
				Kind:   primKindShadow,
			})
			if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
				batches[len(batches)-1].count++
			} else {
				batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
			}
		case scene.OpGradient:
			g := cmd.Gradient
			if g.Bounds.W <= 0 || g.Bounds.H <= 0 || cur.W == 0 || cur.H == 0 {
				continue
			}
			r0, g0, b0, a0 := g.StartColor.Components()
			r1, g1, b1, a1 := g.EndColor.Components()
			idx := len(prims)
			prims = append(prims, GpuPrimitive{
				Bounds: [4]float32{g.Bounds.X, g.Bounds.Y, g.Bounds.W, g.Bounds.H},
				Color0: [4]float32{r0, g0, b0, a0},
				Color1: [4]float32{r1, g1, b1, a1},
				Radii:  [4]float32{g.Radii.TL, g.Radii.TR, g.Radii.BR, g.Radii.BL},
				Params: [4]float32{g.AngleRad, float32(g.Kind), 0, 0},
				Kind:   primKindGradient,
			})
			if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
				batches[len(batches)-1].count++
			} else {
				batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
			}
		case scene.OpGlyphRun:
			gl := cmd.Glyph
			if gl.Bounds.W <= 0 || gl.Bounds.H <= 0 || cur.W == 0 || cur.H == 0 {
				continue
			}
			r0, g0, b0, a0 := gl.Color.Components()
			kind := primKindGlyphR8
			if gl.AtlasKind == scene.AtlasBGRA8 {
				kind = primKindGlyphBGRA
			}
			idx := len(prims)
			prims = append(prims, GpuPrimitive{
				Bounds: [4]float32{gl.Bounds.X, gl.Bounds.Y, gl.Bounds.W, gl.Bounds.H},
				Color0: [4]float32{r0, g0, b0, a0},
				Radii:  [4]float32{gl.U0, gl.V0, gl.U1, gl.V1},
				Kind:   kind,
			})
			if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
				batches[len(batches)-1].count++
			} else {
				batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
			}
		}
	}
	return prims, batches, clipStack
}

func unpackRGBA32(v uint32) [4]float32 {
	return [4]float32{
		float32((v>>24)&0xFF) / 255.0,
		float32((v>>16)&0xFF) / 255.0,
		float32((v>>8)&0xFF) / 255.0,
		float32(v&0xFF) / 255.0,
	}
}

func dlReadF32(data []byte, off int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(data[off : off+4]))
}

// buildBatchesFromDisplayList 直接从二进制 Display List 流零分配解码为 GpuPrimitive 与 drawBatch，
// 跳过 scene.Decode 的中间 Command 切片分配，大幅降低 120Hz 渲染路径的 CPU 与 GC 压力。
func buildBatchesFromDisplayList(
	data []byte,
	physW, physH int,
	scale float32,
	prims []GpuPrimitive,
	batches []drawBatch,
	clipStack []scissorRect,
) (scene.RGBA, []GpuPrimitive, []drawBatch, []scissorRect, error) {
	prims = prims[:0]
	batches = batches[:0]
	clipStack = clipStack[:0]
	if len(data) < scene.HeaderSize {
		return 0, prims, batches, clipStack, scene.ErrTruncated
	}
	magic := binary.LittleEndian.Uint32(data[0:4])
	if magic != scene.Magic {
		return 0, prims, batches, clipStack, fmt.Errorf("%w: got 0x%08x", scene.ErrBadMagic, magic)
	}
	ver := binary.LittleEndian.Uint16(data[4:6])
	if ver != scene.Version {
		return 0, prims, batches, clipStack, fmt.Errorf("%w: got %d", scene.ErrBadVersion, ver)
	}
	clearColor := scene.RGBA(binary.LittleEndian.Uint32(data[8:12]))
	declaredCount := binary.LittleEndian.Uint32(data[12:16])

	if physW <= 0 || physH <= 0 {
		return clearColor, prims, batches, clipStack, nil
	}
	if scale <= 0 {
		scale = 1
	}

	full := scissorRect{0, 0, uint64(physW), uint64(physH)}
	clipStack = append(clipStack, full)
	cur := full

	off := scene.HeaderSize
	var cmdSeen uint32
	for off < len(data) {
		if declaredCount > 0 && cmdSeen >= declaredCount {
			break
		}
		if off+scene.CmdHeaderSize > len(data) {
			return clearColor, prims, batches, clipStack, scene.ErrTruncated
		}
		op := scene.OpCode(binary.LittleEndian.Uint16(data[off : off+2]))
		off += scene.CmdHeaderSize
		cmdSeen++

		switch op {
		case scene.OpPushClip:
			if off+scene.PushClipPayloadSize > len(data) {
				return clearColor, prims, batches, clipStack, scene.ErrTruncated
			}
			r := scene.Rect{
				X: dlReadF32(data, off+0),
				Y: dlReadF32(data, off+4),
				W: dlReadF32(data, off+8),
				H: dlReadF32(data, off+12),
			}
			off += scene.PushClipPayloadSize
			next := intersectScissor(cur, rectToScissor(r, scale, physW, physH))
			clipStack = append(clipStack, next)
			cur = next

		case scene.OpPopClip:
			if len(clipStack) > 1 {
				clipStack = clipStack[:len(clipStack)-1]
				cur = clipStack[len(clipStack)-1]
			}

		case scene.OpQuad:
			if off+scene.QuadPayloadSize > len(data) {
				return clearColor, prims, batches, clipStack, scene.ErrTruncated
			}
			bw := dlReadF32(data, off+8)
			bh := dlReadF32(data, off+12)
			if bw > 0 && bh > 0 && cur.W > 0 && cur.H > 0 {
				idx := len(prims)
				prims = append(prims, GpuPrimitive{
					Bounds: [4]float32{dlReadF32(data, off+0), dlReadF32(data, off+4), bw, bh},
					Color0: unpackRGBA32(binary.LittleEndian.Uint32(data[off+16 : off+20])),
					Color1: unpackRGBA32(binary.LittleEndian.Uint32(data[off+20 : off+24])),
					Radii:  [4]float32{dlReadF32(data, off+24), dlReadF32(data, off+28), dlReadF32(data, off+32), dlReadF32(data, off+36)},
					Params: [4]float32{dlReadF32(data, off+40), float32(binary.LittleEndian.Uint32(data[off+44 : off+48])), 0, 0},
					Kind:   primKindQuad,
				})
				if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
					batches[len(batches)-1].count++
				} else {
					batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
				}
			}
			off += scene.QuadPayloadSize

		case scene.OpShadow:
			if off+scene.ShadowPayloadSize > len(data) {
				return clearColor, prims, batches, clipStack, scene.ErrTruncated
			}
			spread := dlReadF32(data, off+40)
			w := dlReadF32(data, off+8) + 2*spread
			h := dlReadF32(data, off+12) + 2*spread
			if w > 0 && h > 0 && cur.W > 0 && cur.H > 0 {
				idx := len(prims)
				prims = append(prims, GpuPrimitive{
					Bounds: [4]float32{dlReadF32(data, off+0) - spread, dlReadF32(data, off+4) - spread, w, h},
					Color0: unpackRGBA32(binary.LittleEndian.Uint32(data[off+16 : off+20])),
					Radii:  [4]float32{dlReadF32(data, off+20), dlReadF32(data, off+24), dlReadF32(data, off+28), dlReadF32(data, off+32)},
					Params: [4]float32{dlReadF32(data, off+36), 0, 0, 0},
					Kind:   primKindShadow,
				})
				if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
					batches[len(batches)-1].count++
				} else {
					batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
				}
			}
			off += scene.ShadowPayloadSize

		case scene.OpGradient:
			if off+scene.GradientPayloadSize > len(data) {
				return clearColor, prims, batches, clipStack, scene.ErrTruncated
			}
			bw := dlReadF32(data, off+8)
			bh := dlReadF32(data, off+12)
			if bw > 0 && bh > 0 && cur.W > 0 && cur.H > 0 {
				idx := len(prims)
				prims = append(prims, GpuPrimitive{
					Bounds: [4]float32{dlReadF32(data, off+0), dlReadF32(data, off+4), bw, bh},
					Color0: unpackRGBA32(binary.LittleEndian.Uint32(data[off+16 : off+20])),
					Color1: unpackRGBA32(binary.LittleEndian.Uint32(data[off+20 : off+24])),
					Radii:  [4]float32{dlReadF32(data, off+24), dlReadF32(data, off+28), dlReadF32(data, off+32), dlReadF32(data, off+36)},
					Params: [4]float32{dlReadF32(data, off+40), float32(binary.LittleEndian.Uint32(data[off+44 : off+48])), 0, 0},
					Kind:   primKindGradient,
				})
				if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
					batches[len(batches)-1].count++
				} else {
					batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
				}
			}
			off += scene.GradientPayloadSize

		case scene.OpGlyphRun:
			if off+scene.GlyphPayloadSize > len(data) {
				return clearColor, prims, batches, clipStack, scene.ErrTruncated
			}
			bw := dlReadF32(data, off+8)
			bh := dlReadF32(data, off+12)
			if bw > 0 && bh > 0 && cur.W > 0 && cur.H > 0 {
				kind := primKindGlyphR8
				if scene.AtlasKind(binary.LittleEndian.Uint32(data[off+36:off+40])) == scene.AtlasBGRA8 {
					kind = primKindGlyphBGRA
				}
				idx := len(prims)
				prims = append(prims, GpuPrimitive{
					Bounds: [4]float32{dlReadF32(data, off+0), dlReadF32(data, off+4), bw, bh},
					Color0: unpackRGBA32(binary.LittleEndian.Uint32(data[off+32 : off+36])),
					Radii:  [4]float32{dlReadF32(data, off+16), dlReadF32(data, off+20), dlReadF32(data, off+24), dlReadF32(data, off+28)},
					Kind:   kind,
				})
				if len(batches) > 0 && batches[len(batches)-1].scissor == cur {
					batches[len(batches)-1].count++
				} else {
					batches = append(batches, drawBatch{scissor: cur, start: idx, count: 1})
				}
			}
			off += scene.GlyphPayloadSize

		case scene.OpImage:
			if off+scene.ImagePayloadSize > len(data) {
				return clearColor, prims, batches, clipStack, scene.ErrTruncated
			}
			off += scene.ImagePayloadSize

		default:
			return clearColor, prims, batches, clipStack, fmt.Errorf("%w: %d", scene.ErrUnknownOp, op)
		}
	}

	if declaredCount > 0 && cmdSeen != declaredCount {
		return clearColor, prims, batches, clipStack, fmt.Errorf("%w: declared %d, decoded %d", scene.ErrCmdOverflow, declaredCount, cmdSeen)
	}
	return clearColor, prims, batches, clipStack, nil
}

func rectToScissor(r scene.Rect, scale float32, maxW, maxH int) scissorRect {
	x0 := clampInt(int(math.Floor(float64(r.X*scale))), 0, maxW)
	y0 := clampInt(int(math.Floor(float64(r.Y*scale))), 0, maxH)
	x1 := clampInt(int(math.Ceil(float64((r.X+r.W)*scale))), 0, maxW)
	y1 := clampInt(int(math.Ceil(float64((r.Y+r.H)*scale))), 0, maxH)
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	return scissorRect{uint64(x0), uint64(y0), uint64(x1 - x0), uint64(y1 - y0)}
}

func intersectScissor(a, b scissorRect) scissorRect {
	ax1, ay1 := a.X+a.W, a.Y+a.H
	bx1, by1 := b.X+b.W, b.Y+b.H
	x0 := a.X
	if b.X > x0 {
		x0 = b.X
	}
	y0 := a.Y
	if b.Y > y0 {
		y0 = b.Y
	}
	x1 := ax1
	if bx1 < x1 {
		x1 = bx1
	}
	y1 := ay1
	if by1 < y1 {
		y1 = by1
	}
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	return scissorRect{x0, y0, x1 - x0, y1 - y0}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// mslShaderSource 是内嵌的 Metal Shading Language 源码，运行时通过 MTLDevice 编译，
// 零构建期 Xcode/metal-cli 依赖，算法与 runtime/gfx/raster 逐公式对齐。
const mslShaderSource = `
#include <metal_stdlib>
using namespace metal;

struct GpuPrimitive {
    float4 bounds;
    float4 color0;
    float4 color1;
    float4 radii;
    float4 params;
    uint   kind;
    uint   pad0;
    uint   pad1;
    uint   pad2;
};

struct FrameUniforms {
    float2 viewportSize;
    float  scale;
    float  pad;
};

struct VertexOut {
    float4 position [[position]];
    float2 logicalPos;
    uint   instanceIdx [[flat]];
};

vertex VertexOut tynel_prim_vertex(
    uint vid [[vertex_id]],
    uint iid [[instance_id]],
    constant GpuPrimitive* prims [[buffer(0)]],
    constant FrameUniforms& u [[buffer(1)]],
    constant uint& baseInstance [[buffer(2)]]
) {
    uint idx = baseInstance + iid;
    GpuPrimitive p = prims[idx];

    float pad = (p.kind == 1u) ? (p.params.x * 3.0 + 2.0 / u.scale) : (1.0 / u.scale);
    float2 corner = float2(float(vid & 1u), float((vid >> 1u) & 1u));
    float2 origin = p.bounds.xy - float2(pad, pad);
    float2 size   = p.bounds.zw + float2(pad * 2.0, pad * 2.0);
    float2 logical = origin + corner * size;

    float2 phys = logical * u.scale;
    float2 ndc;
    ndc.x = (phys.x / u.viewportSize.x) * 2.0 - 1.0;
    ndc.y = 1.0 - (phys.y / u.viewportSize.y) * 2.0;

    VertexOut out;
    out.position = float4(ndc, 0.0, 1.0);
    out.logicalPos = logical;
    out.instanceIdx = idx;
    return out;
}

static inline float rounded_rect_sdf(float2 p, float4 rect, float4 radii, float style) {
    float2 c = rect.xy + rect.zw * 0.5;
    float2 b = rect.zw * 0.5;
    float2 q = p - c;

    float r = (q.x > 0.0) ? ((q.y > 0.0) ? radii.z : radii.y)
                          : ((q.y > 0.0) ? radii.w : radii.x);
    r = clamp(r, 0.0, min(b.x, b.y));

    float2 d = abs(q) - b + float2(r, r);
    float2 u = max(d, 0.0);
    float outside;
    if (style > 0.5 && u.x > 0.0 && u.y > 0.0) {
        float u2x = u.x * u.x;
        float u2y = u.y * u.y;
        outside = pow(u2x * u2x + u2y * u2y, 0.25);
    } else {
        outside = length(u);
    }
    float inside = min(max(d.x, d.y), 0.0);
    return inside + outside - r;
}

static inline float approx_erf(float x) {
    float ax = fabs(x);
    float t = 1.0 + ax * (0.278393 + ax * (0.230389 + ax * (0.000972 + ax * 0.078108)));
    float t2 = t * t;
    float y = 1.0 - 1.0 / (t2 * t2);
    return (x < 0.0) ? -y : y;
}

fragment float4 tynel_prim_fragment(
    VertexOut in [[stage_in]],
    constant GpuPrimitive* prims [[buffer(0)]],
    constant FrameUniforms& u [[buffer(1)]],
    texture2d<float> atlasR8 [[texture(0)]],
    texture2d<float> atlasBGRA [[texture(1)]]
) {
    GpuPrimitive p = prims[in.instanceIdx];

    if (p.kind == 0u) {
        // Quad (filled + optional border + circular/squircle corners)
        float d = rounded_rect_sdf(in.logicalPos, p.bounds, p.radii, p.params.y);
        float outerA = clamp(0.5 - d * u.scale, 0.0, 1.0);
        if (outerA <= 0.0) {
            discard_fragment();
        }
        float4 bg = p.color0;
        float4 out = float4(bg.rgb * bg.a * outerA, bg.a * outerA);

        float bw = p.params.x;
        float4 bc = p.color1;
        if (bw > 0.0 && bc.a > 0.0) {
            float innerA = clamp(0.5 - (d + bw) * u.scale, 0.0, 1.0);
            float borderMask = outerA * (1.0 - innerA);
            if (borderMask > 0.0) {
                float bAlpha = bc.a * borderMask;
                float invB = 1.0 - bAlpha;
                out = float4(bc.rgb * bAlpha + out.rgb * invB, bAlpha + out.a * invB);
            }
        }
        return out;
    }

    if (p.kind == 1u) {
        // Analytical Gaussian rounded-box shadow
        float sigma = max(p.params.x * 0.5, 0.5);
        float d = rounded_rect_sdf(in.logicalPos, p.bounds, p.radii, 0.0);
        float cov = 0.5 * (1.0 - approx_erf(d / (sigma * 1.41421356)));
        if (cov <= 1e-4) {
            discard_fragment();
        }
        float a = p.color0.a * cov;
        return float4(p.color0.rgb * a, a);
    }

    if (p.kind == 3u || p.kind == 4u) {
        // Glyph quad sampling R8 grayscale or BGRA8 color emoji atlas
        constexpr sampler glyphSampler(coord::normalized, address::clamp_to_edge, filter::linear);
        float2 t = (in.logicalPos - p.bounds.xy) / p.bounds.zw;
        if (t.x < 0.0 || t.x > 1.0 || t.y < 0.0 || t.y > 1.0) {
            discard_fragment();
        }
        float2 uv = mix(p.radii.xy, p.radii.zw, t);
        if (p.kind == 3u) {
            float cov = atlasR8.sample(glyphSampler, uv).r;
            float a = p.color0.a * cov;
            if (a <= 0.0) {
                discard_fragment();
            }
            return float4(p.color0.rgb * a, a);
        }
        float4 texel = atlasBGRA.sample(glyphSampler, uv);
        if (texel.a <= 0.0) {
            discard_fragment();
        }
        return texel * p.color0.a;
    }

    // Linear gradient clipped to rounded rect
    float d = rounded_rect_sdf(in.logicalPos, p.bounds, p.radii, 0.0);
    float outerA = clamp(0.5 - d * u.scale, 0.0, 1.0);
    if (outerA <= 0.0) {
        discard_fragment();
    }
    float2 dir = float2(cos(p.params.x), sin(p.params.x));
    float2 normPos = (in.logicalPos - p.bounds.xy) / p.bounds.zw - float2(0.5, 0.5);
    float t = clamp(dot(normPos, dir) + 0.5, 0.0, 1.0);
    float4 c = mix(p.color0, p.color1, t);
    float a = c.a * outerA;
    return float4(c.rgb * a, a);
}
`
