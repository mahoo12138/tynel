// Package raster 提供消费同一份 scene.Scene Display List 的纯 Go CPU 参考光栅器，
// 与 Metal MSL Shader 采用完全一致的解析 SDF/阴影/渐变/预乘混合公式，
// 用于无头环境渲染以及 Metal vs CPU 像素级自动化差分回归测试。
package raster

import (
	"fmt"
	"math"

	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
)

// Image 表示 BGRA8Unorm 格式（与 Metal CAMetalLayer/MTLTexture 一致）的物理像素帧缓冲。
type Image struct {
	Width  int
	Height int
	Scale  float32
	Pixels []byte // len = Width * Height * 4 (B, G, R, A)
}

// NewImage 分配指定物理尺寸的 BGRA8 帧缓冲。
func NewImage(width, height int, scale float32) *Image {
	if scale <= 0 {
		scale = 1
	}
	return &Image{
		Width:  width,
		Height: height,
		Scale:  scale,
		Pixels: make([]byte, width*height*4),
	}
}

// Render 将 scene.Scene 光栅化到目标 BGRA8 图像中（不含字形图集）。
func Render(sc *scene.Scene, width, height int, scale float32) *Image {
	return RenderWithAtlas(sc, width, height, scale, nil)
}

// RenderWithAtlas 将 scene.Scene 光栅化到目标 BGRA8 图像中，支持通过 atlases 渲染 OpGlyphRun（R8 灰度文本与 BGRA8 彩色 Emoji）。
func RenderWithAtlas(sc *scene.Scene, width, height int, scale float32, atlases *atlas.Set) *Image {
	img := NewImage(width, height, scale)
	if sc == nil || width <= 0 || height <= 0 {
		return img
	}

	// 1. 以 ClearColor 清屏（预乘后写入 BGRA8）。
	cr, cg, cb, ca := sc.ClearColor.Components()
	clearB := toByte(cb * ca)
	clearG := toByte(cg * ca)
	clearR := toByte(cr * ca)
	clearA := toByte(ca)
	for i := 0; i < len(img.Pixels); i += 4 {
		img.Pixels[i+0] = clearB
		img.Pixels[i+1] = clearG
		img.Pixels[i+2] = clearR
		img.Pixels[i+3] = clearA
	}

	fullClip := clipBox{0, 0, width, height}
	clipStack := []clipBox{fullClip}
	curClip := fullClip

	for _, cmd := range sc.Commands {
		switch cmd.Op {
		case scene.OpPushClip:
			next := intersectClip(curClip, rectToClipBox(cmd.Clip, scale, width, height))
			clipStack = append(clipStack, next)
			curClip = next
		case scene.OpPopClip:
			if len(clipStack) > 1 {
				clipStack = clipStack[:len(clipStack)-1]
				curClip = clipStack[len(clipStack)-1]
			}
		case scene.OpQuad:
			img.drawQuad(cmd.Quad, curClip)
		case scene.OpShadow:
			img.drawShadow(cmd.Shadow, curClip)
		case scene.OpGradient:
			img.drawGradient(cmd.Gradient, curClip)
		case scene.OpGlyphRun:
			if atlases != nil {
				img.drawGlyph(cmd.Glyph, curClip, atlases)
			}
		}
	}
	return img
}

type clipBox struct {
	x0, y0, x1, y1 int
}

func rectToClipBox(r scene.Rect, scale float32, maxW, maxH int) clipBox {
	x0 := int(math.Floor(float64(r.X * scale)))
	y0 := int(math.Floor(float64(r.Y * scale)))
	x1 := int(math.Ceil(float64((r.X + r.W) * scale)))
	y1 := int(math.Ceil(float64((r.Y + r.H) * scale)))
	return clipBox{
		x0: clampInt(x0, 0, maxW),
		y0: clampInt(y0, 0, maxH),
		x1: clampInt(x1, 0, maxW),
		y1: clampInt(y1, 0, maxH),
	}
}

func intersectClip(a, b clipBox) clipBox {
	x0 := maxInt(a.x0, b.x0)
	y0 := maxInt(a.y0, b.y0)
	x1 := minInt(a.x1, b.x1)
	y1 := minInt(a.y1, b.y1)
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	return clipBox{x0, y0, x1, y1}
}

func (img *Image) drawQuad(q scene.Quad, clip clipBox) {
	if q.Bounds.W <= 0 || q.Bounds.H <= 0 {
		return
	}
	box := intersectClip(clip, rectToClipBox(scene.Rect{
		X: q.Bounds.X - 1/img.Scale,
		Y: q.Bounds.Y - 1/img.Scale,
		W: q.Bounds.W + 2/img.Scale,
		H: q.Bounds.H + 2/img.Scale,
	}, img.Scale, img.Width, img.Height))
	if box.x0 >= box.x1 || box.y0 >= box.y1 {
		return
	}

	br, bg, bb, ba := q.BgColor.Components()
	er, eg, eb, ea := q.BorderColor.Components()
	invScale := 1.0 / img.Scale

	for py := box.y0; py < box.y1; py++ {
		ly := (float32(py) + 0.5) * invScale
		rowOff := py * img.Width * 4
		for px := box.x0; px < box.x1; px++ {
			lx := (float32(px) + 0.5) * invScale
			d := roundedRectSDF(lx, ly, q.Bounds, q.Radii, q.CornerStyle)
			outerA := clamp01(0.5 - d*img.Scale)
			if outerA <= 0 {
				continue
			}

			// 底层填充（预乘）
			sr := br * ba * outerA
			sg := bg * ba * outerA
			sb := bb * ba * outerA
			sa := ba * outerA

			// 若有描边，按内缩 SDF 计算边框遮罩并 SrcOver 合成到填充之上
			if q.BorderWidth > 0 && ea > 0 {
				innerA := clamp01(0.5 - (d+q.BorderWidth)*img.Scale)
				borderMask := outerA * (1.0 - innerA)
				if borderMask > 0 {
					bAlpha := ea * borderMask
					invB := 1.0 - bAlpha
					sr = er*bAlpha + sr*invB
					sg = eg*bAlpha + sg*invB
					sb = eb*bAlpha + sb*invB
					sa = bAlpha + sa*invB
				}
			}

			img.blendPremul(rowOff+px*4, sr, sg, sb, sa)
		}
	}
}

func (img *Image) drawShadow(s scene.Shadow, clip clipBox) {
	if s.Bounds.W <= 0 || s.Bounds.H <= 0 {
		return
	}
	expanded := scene.Rect{
		X: s.Bounds.X - s.Spread,
		Y: s.Bounds.Y - s.Spread,
		W: s.Bounds.W + 2*s.Spread,
		H: s.Bounds.H + 2*s.Spread,
	}
	if expanded.W <= 0 || expanded.H <= 0 {
		return
	}
	pad := s.BlurRadius*3.0 + 2.0/img.Scale
	box := intersectClip(clip, rectToClipBox(scene.Rect{
		X: expanded.X - pad,
		Y: expanded.Y - pad,
		W: expanded.W + 2*pad,
		H: expanded.H + 2*pad,
	}, img.Scale, img.Width, img.Height))
	if box.x0 >= box.x1 || box.y0 >= box.y1 {
		return
	}

	cr, cg, cb, ca := s.Color.Components()
	if ca <= 0 {
		return
	}
	sigma := s.BlurRadius * 0.5
	if sigma < 0.5 {
		sigma = 0.5
	}
	invSigmaSqrt2 := float32(1.0 / (float64(sigma) * math.Sqrt2))
	invScale := 1.0 / img.Scale

	for py := box.y0; py < box.y1; py++ {
		ly := (float32(py) + 0.5) * invScale
		rowOff := py * img.Width * 4
		for px := box.x0; px < box.x1; px++ {
			lx := (float32(px) + 0.5) * invScale
			d := roundedRectSDF(lx, ly, expanded, s.Radii, scene.CornerCircular)
			cov := 0.5 * (1.0 - approxErf(d*invSigmaSqrt2))
			if cov <= 1e-4 {
				continue
			}
			a := ca * cov
			img.blendPremul(rowOff+px*4, cr*a, cg*a, cb*a, a)
		}
	}
}

func (img *Image) drawGradient(g scene.Gradient, clip clipBox) {
	if g.Bounds.W <= 0 || g.Bounds.H <= 0 {
		return
	}
	box := intersectClip(clip, rectToClipBox(scene.Rect{
		X: g.Bounds.X - 1/img.Scale,
		Y: g.Bounds.Y - 1/img.Scale,
		W: g.Bounds.W + 2/img.Scale,
		H: g.Bounds.H + 2/img.Scale,
	}, img.Scale, img.Width, img.Height))
	if box.x0 >= box.x1 || box.y0 >= box.y1 {
		return
	}

	sr, sg, sb, sa := g.StartColor.Components()
	er, eg, eb, ea := g.EndColor.Components()
	dirX := float32(math.Cos(float64(g.AngleRad)))
	dirY := float32(math.Sin(float64(g.AngleRad)))
	invW := 1.0 / g.Bounds.W
	invH := 1.0 / g.Bounds.H
	invScale := 1.0 / img.Scale

	for py := box.y0; py < box.y1; py++ {
		ly := (float32(py) + 0.5) * invScale
		ny := (ly-g.Bounds.Y)*invH - 0.5
		rowOff := py * img.Width * 4
		for px := box.x0; px < box.x1; px++ {
			lx := (float32(px) + 0.5) * invScale
			d := roundedRectSDF(lx, ly, g.Bounds, g.Radii, scene.CornerCircular)
			outerA := clamp01(0.5 - d*img.Scale)
			if outerA <= 0 {
				continue
			}
			nx := (lx-g.Bounds.X)*invW - 0.5
			t := clamp01(nx*dirX + ny*dirY + 0.5)
			r := sr + (er-sr)*t
			gr := sg + (eg-sg)*t
			b := sb + (eb-sb)*t
			a := (sa + (ea-sa)*t) * outerA
			img.blendPremul(rowOff+px*4, r*a, gr*a, b*a, a)
		}
	}
}

func (img *Image) drawGlyph(g scene.Glyph, clip clipBox, atlases *atlas.Set) {
	if g.Bounds.W <= 0 || g.Bounds.H <= 0 || atlases == nil {
		return
	}
	box := intersectClip(clip, rectToClipBox(g.Bounds, img.Scale, img.Width, img.Height))
	if box.x0 >= box.x1 || box.y0 >= box.y1 {
		return
	}
	cr, cg, cb, ca := g.Color.Components()
	invW := 1.0 / g.Bounds.W
	invH := 1.0 / g.Bounds.H
	invScale := 1.0 / img.Scale

	for py := box.y0; py < box.y1; py++ {
		ly := (float32(py) + 0.5) * invScale
		ty := (ly - g.Bounds.Y) * invH
		if ty < 0 || ty > 1 {
			continue
		}
		v := g.V0 + (g.V1-g.V0)*ty
		rowOff := py * img.Width * 4
		for px := box.x0; px < box.x1; px++ {
			lx := (float32(px) + 0.5) * invScale
			tx := (lx - g.Bounds.X) * invW
			if tx < 0 || tx > 1 {
				continue
			}
			u := g.U0 + (g.U1-g.U0)*tx
			if g.AtlasKind == scene.AtlasBGRA8 {
				if atlases.BGRA8 == nil {
					continue
				}
				r, gr, b, a := atlases.BGRA8.SampleBGRA8(u, v)
				if a <= 0 {
					continue
				}
				img.blendPremul(rowOff+px*4, r*ca, gr*ca, b*ca, a*ca)
			} else {
				if atlases.R8 == nil {
					continue
				}
				cov := atlases.R8.SampleR8(u, v)
				a := ca * cov
				if a <= 0 {
					continue
				}
				img.blendPremul(rowOff+px*4, cr*a, cg*a, cb*a, a)
			}
		}
	}
}

func (img *Image) blendPremul(off int, sr, sg, sb, sa float32) {
	if sa <= 0 {
		return
	}
	invA := 1.0 - sa
	db := float32(img.Pixels[off+0]) / 255.0
	dg := float32(img.Pixels[off+1]) / 255.0
	dr := float32(img.Pixels[off+2]) / 255.0
	da := float32(img.Pixels[off+3]) / 255.0

	img.Pixels[off+0] = toByte(sb + db*invA)
	img.Pixels[off+1] = toByte(sg + dg*invA)
	img.Pixels[off+2] = toByte(sr + dr*invA)
	img.Pixels[off+3] = toByte(sa + da*invA)
}

// roundedRectSDF 与 Metal MSL Shader 中的 rounded_rect_sdf 保持逐公式一致。
func roundedRectSDF(px, py float32, rect scene.Rect, radii scene.Radii, style scene.CornerStyle) float32 {
	cx := rect.X + rect.W*0.5
	cy := rect.Y + rect.H*0.5
	bx := rect.W * 0.5
	by := rect.H * 0.5
	qx := px - cx
	qy := py - cy

	var r float32
	if qx > 0 {
		if qy > 0 {
			r = radii.BR
		} else {
			r = radii.TR
		}
	} else {
		if qy > 0 {
			r = radii.BL
		} else {
			r = radii.TL
		}
	}
	maxR := bx
	if by < maxR {
		maxR = by
	}
	if r > maxR {
		r = maxR
	}
	if r < 0 {
		r = 0
	}

	dx := absF32(qx) - bx + r
	dy := absF32(qy) - by + r
	outside := float32(0)
	ux := maxF32(dx, 0)
	uy := maxF32(dy, 0)
	if style == scene.CornerSquircle && ux > 0 && uy > 0 {
		u4 := ux*ux*ux*ux + uy*uy*uy*uy
		outside = float32(math.Pow(float64(u4), 0.25))
	} else {
		outside = float32(math.Hypot(float64(ux), float64(uy)))
	}
	inside := minF32(maxF32(dx, dy), 0)
	return inside + outside - r
}

// approxErf 采用 Abramowitz & Stegun 7.1.27 近似（最大误差 < 5e-4），与 MSL Shader 完全一致。
func approxErf(x float32) float32 {
	ax := absF32(x)
	t := 1.0 + ax*(0.278393+ax*(0.230389+ax*(0.000972+ax*0.078108)))
	t2 := t * t
	y := 1.0 - 1.0/(t2*t2)
	if x < 0 {
		return -y
	}
	return y
}

// DiffReport 记录两张同尺寸图像的像素级差分结果。
type DiffReport struct {
	TotalPixels     int
	MismatchedCount int
	MaxChannelDiff  int
	MismatchRatio   float64
}

// CompareImages 比较两张 BGRA8 图像，统计超过 maxChannelDiff 容差的像素比例。
func CompareImages(a, b *Image, maxChannelDiff int) (DiffReport, error) {
	if a == nil || b == nil {
		return DiffReport{}, fmt.Errorf("raster.CompareImages: nil 图像")
	}
	if a.Width != b.Width || a.Height != b.Height || len(a.Pixels) != len(b.Pixels) {
		return DiffReport{}, fmt.Errorf("raster.CompareImages: 尺寸不匹配 (%dx%d vs %dx%d)", a.Width, a.Height, b.Width, b.Height)
	}
	rep := DiffReport{TotalPixels: a.Width * a.Height}
	for i := 0; i < len(a.Pixels); i += 4 {
		pixelMax := 0
		for c := 0; c < 4; c++ {
			diff := int(a.Pixels[i+c]) - int(b.Pixels[i+c])
			if diff < 0 {
				diff = -diff
			}
			if diff > pixelMax {
				pixelMax = diff
			}
		}
		if pixelMax > rep.MaxChannelDiff {
			rep.MaxChannelDiff = pixelMax
		}
		if pixelMax > maxChannelDiff {
			rep.MismatchedCount++
		}
	}
	if rep.TotalPixels > 0 {
		rep.MismatchRatio = float64(rep.MismatchedCount) / float64(rep.TotalPixels)
	}
	return rep, nil
}

func toByte(v float32) byte {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return byte(v*255.0 + 0.5)
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func maxF32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minF32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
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

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
