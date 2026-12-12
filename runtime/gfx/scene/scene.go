// Package scene 定义 Tynel UI 框架与底层图形渲染器（Metal / CPU 光栅器）之间的
// 紧凑二进制 Display List 协议（小端序），可直接由纯 Tynel 代码经 @tynel/bytes 零分配编码。
package scene

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	// Magic 是 Display List 帧头魔数（ASCII "TYDL" 的小端序表示）。
	Magic uint32 = 0x4C445954
	// Version 是当前 Display List 二进制协议版本。
	Version uint16 = 1

	// HeaderSize 是帧头固定字节数。
	HeaderSize = 16
	// CmdHeaderSize 是每条命令固定头部字节数（OpCode u16 + Flags u16）。
	CmdHeaderSize = 4
)

// OpCode 标识 Display List 中的绘制命令类型。
type OpCode uint16

const (
	OpPushClip OpCode = 1
	OpPopClip  OpCode = 2
	OpQuad     OpCode = 3
	OpShadow   OpCode = 4
	OpGradient OpCode = 5
	OpGlyphRun OpCode = 6
	OpImage    OpCode = 7
)

// CornerStyle 控制矩形圆角曲线形状。
type CornerStyle uint32

const (
	CornerCircular CornerStyle = 0
	CornerSquircle CornerStyle = 1
)

// GradientKind 控制渐变类型。
type GradientKind uint32

const (
	GradientLinear GradientKind = 0
)

// AtlasKind 控制字形图集格式（供 Phase 3 CoreText 使用）。
type AtlasKind uint32

const (
	AtlasR8    AtlasKind = 0
	AtlasBGRA8 AtlasKind = 1
)

// 固定命令载荷字节数（不含 4 字节命令头）。
const (
	PushClipPayloadSize = 16 // 4 * f32
	PopClipPayloadSize  = 0
	QuadPayloadSize     = 48 // 4*f32 + 2*u32 + 4*f32 + f32 + u32
	ShadowPayloadSize   = 44 // 4*f32 + u32 + 4*f32 + 2*f32
	GradientPayloadSize = 48 // 4*f32 + 2*u32 + 4*f32 + f32 + u32
	GlyphPayloadSize    = 40 // 4*f32 + 4*f32 + u32 + u32
	ImagePayloadSize    = 40 // 4*f32 + 4*f32 + u32 + u32
)

// RGBA 表示非预乘 8 位每通道颜色，打包格式为 0xRRGGBBAA。
type RGBA uint32

// PackRGBA 按 0xRRGGBBAA 格式打包颜色。
func PackRGBA(r, g, b, a uint8) RGBA {
	return RGBA(uint32(r)<<24 | uint32(g)<<16 | uint32(b)<<8 | uint32(a))
}

// Components 解包为 [0, 1] 浮点 RGBA 分量。
func (c RGBA) Components() (r, g, b, a float32) {
	r = float32((uint32(c)>>24)&0xFF) / 255.0
	g = float32((uint32(c)>>16)&0xFF) / 255.0
	b = float32((uint32(c)>>8)&0xFF) / 255.0
	a = float32(uint32(c)&0xFF) / 255.0
	return
}

// Rect 表示逻辑像素坐标系下的轴对齐矩形（左上角原点，Y 轴向下）。
type Rect struct {
	X, Y, W, H float32
}

// Radii 表示四角圆角半径（左上、右上、右下、左下）。
type Radii struct {
	TL, TR, BR, BL float32
}

// Quad 描述一个圆角矩形（支持独立四角圆角、Apple 连续圆角与抗锯齿内描边）。
type Quad struct {
	Bounds      Rect
	BgColor     RGBA
	BorderColor RGBA
	Radii       Radii
	BorderWidth float32
	CornerStyle CornerStyle
}

// Shadow 描述一个解析高斯圆角阴影。
type Shadow struct {
	Bounds     Rect
	Color      RGBA
	Radii      Radii
	BlurRadius float32
	Spread     float32
}

// Gradient 描述一个圆角线性渐变矩形。
type Gradient struct {
	Bounds     Rect
	StartColor RGBA
	EndColor   RGBA
	Radii      Radii
	AngleRad   float32
	Kind       GradientKind
}

// Glyph 描述单个字形四边形（Phase 3 CoreText Atlas 复用此协议）。
type Glyph struct {
	Bounds    Rect
	U0, V0    float32
	U1, V1    float32
	Color     RGBA
	AtlasKind AtlasKind
}

// ImageQuad 描述单个贴图四边形。
type ImageQuad struct {
	Bounds    Rect
	U0, V0    float32
	U1, V1    float32
	Tint      RGBA
	TextureID uint32
}

// Command 表示一条已解码的 Display List 命令。
type Command struct {
	Op       OpCode
	Clip     Rect
	Quad     Quad
	Shadow   Shadow
	Gradient Gradient
	Glyph    Glyph
	Image    ImageQuad
}

// Scene 表示解码后的一帧绘制场景。
type Scene struct {
	ClearColor RGBA
	Flags      uint16
	Commands   []Command
}

var (
	ErrTruncated   = errors.New("scene: Display List 缓冲区截断")
	ErrBadMagic    = errors.New("scene: 无效的 Display List 魔数")
	ErrBadVersion  = errors.New("scene: 不支持的 Display List 协议版本")
	ErrUnknownOp   = errors.New("scene: 未知的 Display List 命令码")
	ErrCmdOverflow = errors.New("scene: 命令数量与缓冲区长度不匹配")
)

// Decode 将紧凑小端序二进制 Display List 解码为 Scene。
func Decode(data []byte) (*Scene, error) {
	if len(data) < HeaderSize {
		return nil, ErrTruncated
	}
	magic := binary.LittleEndian.Uint32(data[0:4])
	if magic != Magic {
		return nil, fmt.Errorf("%w: got 0x%08x", ErrBadMagic, magic)
	}
	ver := binary.LittleEndian.Uint16(data[4:6])
	if ver != Version {
		return nil, fmt.Errorf("%w: got %d", ErrBadVersion, ver)
	}
	flags := binary.LittleEndian.Uint16(data[6:8])
	clearColor := RGBA(binary.LittleEndian.Uint32(data[8:12]))
	declaredCount := binary.LittleEndian.Uint32(data[12:16])

	capHint := int(declaredCount)
	if capHint <= 0 || capHint > 65536 {
		capHint = 64
	}
	sc := &Scene{
		ClearColor: clearColor,
		Flags:      flags,
		Commands:   make([]Command, 0, capHint),
	}

	off := HeaderSize
	for off < len(data) {
		if declaredCount > 0 && uint32(len(sc.Commands)) >= declaredCount {
			break
		}
		if off+CmdHeaderSize > len(data) {
			return nil, ErrTruncated
		}
		op := OpCode(binary.LittleEndian.Uint16(data[off : off+2]))
		off += CmdHeaderSize

		switch op {
		case OpPushClip:
			if off+PushClipPayloadSize > len(data) {
				return nil, ErrTruncated
			}
			sc.Commands = append(sc.Commands, Command{
				Op: op,
				Clip: Rect{
					X: readF32(data, off+0),
					Y: readF32(data, off+4),
					W: readF32(data, off+8),
					H: readF32(data, off+12),
				},
			})
			off += PushClipPayloadSize

		case OpPopClip:
			sc.Commands = append(sc.Commands, Command{Op: op})

		case OpQuad:
			if off+QuadPayloadSize > len(data) {
				return nil, ErrTruncated
			}
			sc.Commands = append(sc.Commands, Command{
				Op: op,
				Quad: Quad{
					Bounds: Rect{
						X: readF32(data, off+0),
						Y: readF32(data, off+4),
						W: readF32(data, off+8),
						H: readF32(data, off+12),
					},
					BgColor:     RGBA(binary.LittleEndian.Uint32(data[off+16 : off+20])),
					BorderColor: RGBA(binary.LittleEndian.Uint32(data[off+20 : off+24])),
					Radii: Radii{
						TL: readF32(data, off+24),
						TR: readF32(data, off+28),
						BR: readF32(data, off+32),
						BL: readF32(data, off+36),
					},
					BorderWidth: readF32(data, off+40),
					CornerStyle: CornerStyle(binary.LittleEndian.Uint32(data[off+44 : off+48])),
				},
			})
			off += QuadPayloadSize

		case OpShadow:
			if off+ShadowPayloadSize > len(data) {
				return nil, ErrTruncated
			}
			sc.Commands = append(sc.Commands, Command{
				Op: op,
				Shadow: Shadow{
					Bounds: Rect{
						X: readF32(data, off+0),
						Y: readF32(data, off+4),
						W: readF32(data, off+8),
						H: readF32(data, off+12),
					},
					Color: RGBA(binary.LittleEndian.Uint32(data[off+16 : off+20])),
					Radii: Radii{
						TL: readF32(data, off+20),
						TR: readF32(data, off+24),
						BR: readF32(data, off+28),
						BL: readF32(data, off+32),
					},
					BlurRadius: readF32(data, off+36),
					Spread:     readF32(data, off+40),
				},
			})
			off += ShadowPayloadSize

		case OpGradient:
			if off+GradientPayloadSize > len(data) {
				return nil, ErrTruncated
			}
			sc.Commands = append(sc.Commands, Command{
				Op: op,
				Gradient: Gradient{
					Bounds: Rect{
						X: readF32(data, off+0),
						Y: readF32(data, off+4),
						W: readF32(data, off+8),
						H: readF32(data, off+12),
					},
					StartColor: RGBA(binary.LittleEndian.Uint32(data[off+16 : off+20])),
					EndColor:   RGBA(binary.LittleEndian.Uint32(data[off+20 : off+24])),
					Radii: Radii{
						TL: readF32(data, off+24),
						TR: readF32(data, off+28),
						BR: readF32(data, off+32),
						BL: readF32(data, off+36),
					},
					AngleRad: readF32(data, off+40),
					Kind:     GradientKind(binary.LittleEndian.Uint32(data[off+44 : off+48])),
				},
			})
			off += GradientPayloadSize

		case OpGlyphRun:
			if off+GlyphPayloadSize > len(data) {
				return nil, ErrTruncated
			}
			sc.Commands = append(sc.Commands, Command{
				Op: op,
				Glyph: Glyph{
					Bounds: Rect{
						X: readF32(data, off+0),
						Y: readF32(data, off+4),
						W: readF32(data, off+8),
						H: readF32(data, off+12),
					},
					U0:        readF32(data, off+16),
					V0:        readF32(data, off+20),
					U1:        readF32(data, off+24),
					V1:        readF32(data, off+28),
					Color:     RGBA(binary.LittleEndian.Uint32(data[off+32 : off+36])),
					AtlasKind: AtlasKind(binary.LittleEndian.Uint32(data[off+36 : off+40])),
				},
			})
			off += GlyphPayloadSize

		case OpImage:
			if off+ImagePayloadSize > len(data) {
				return nil, ErrTruncated
			}
			sc.Commands = append(sc.Commands, Command{
				Op: op,
				Image: ImageQuad{
					Bounds: Rect{
						X: readF32(data, off+0),
						Y: readF32(data, off+4),
						W: readF32(data, off+8),
						H: readF32(data, off+12),
					},
					U0:        readF32(data, off+16),
					V0:        readF32(data, off+20),
					U1:        readF32(data, off+24),
					V1:        readF32(data, off+28),
					Tint:      RGBA(binary.LittleEndian.Uint32(data[off+32 : off+36])),
					TextureID: binary.LittleEndian.Uint32(data[off+36 : off+40]),
				},
			})
			off += ImagePayloadSize

		default:
			return nil, fmt.Errorf("%w: %d", ErrUnknownOp, op)
		}
	}

	if declaredCount > 0 && uint32(len(sc.Commands)) != declaredCount {
		return nil, fmt.Errorf("%w: declared %d, decoded %d", ErrCmdOverflow, declaredCount, len(sc.Commands))
	}
	return sc, nil
}

// Encoder 提供 Go 侧零分配复用的 Display List 编码器（供测试、基准与参考工具使用）。
type Encoder struct {
	buf      []byte
	cmdCount uint32
}

// NewEncoder 创建带初始容量的 Display List 编码器。
func NewEncoder(initialCap int) *Encoder {
	if initialCap < HeaderSize {
		initialCap = 256
	}
	return &Encoder{buf: make([]byte, 0, initialCap)}
}

// Reset 重置编码器并写入新帧头（保留底层容量实现零分配复用）。
func (e *Encoder) Reset(clearColor RGBA) {
	e.buf = e.buf[:0]
	e.cmdCount = 0
	var hdr [HeaderSize]byte
	binary.LittleEndian.PutUint32(hdr[0:4], Magic)
	binary.LittleEndian.PutUint16(hdr[4:6], Version)
	binary.LittleEndian.PutUint16(hdr[6:8], 0)
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(clearColor))
	binary.LittleEndian.PutUint32(hdr[12:16], 0)
	e.buf = append(e.buf, hdr[:]...)
}

func (e *Encoder) appendCmdHeader(op OpCode) {
	var h [CmdHeaderSize]byte
	binary.LittleEndian.PutUint16(h[0:2], uint16(op))
	binary.LittleEndian.PutUint16(h[2:4], 0)
	e.buf = append(e.buf, h[:]...)
	e.cmdCount++
}

func (e *Encoder) appendF32(v float32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], math.Float32bits(v))
	e.buf = append(e.buf, b[:]...)
}

func (e *Encoder) appendU32(v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	e.buf = append(e.buf, b[:]...)
}

// PushClip 压入裁剪矩形。
func (e *Encoder) PushClip(r Rect) {
	e.appendCmdHeader(OpPushClip)
	e.appendF32(r.X)
	e.appendF32(r.Y)
	e.appendF32(r.W)
	e.appendF32(r.H)
}

// PopClip 弹出栈顶裁剪矩形。
func (e *Encoder) PopClip() {
	e.appendCmdHeader(OpPopClip)
}

// Quad 写入圆角矩形命令。
func (e *Encoder) Quad(q Quad) {
	e.appendCmdHeader(OpQuad)
	e.appendF32(q.Bounds.X)
	e.appendF32(q.Bounds.Y)
	e.appendF32(q.Bounds.W)
	e.appendF32(q.Bounds.H)
	e.appendU32(uint32(q.BgColor))
	e.appendU32(uint32(q.BorderColor))
	e.appendF32(q.Radii.TL)
	e.appendF32(q.Radii.TR)
	e.appendF32(q.Radii.BR)
	e.appendF32(q.Radii.BL)
	e.appendF32(q.BorderWidth)
	e.appendU32(uint32(q.CornerStyle))
}

// Shadow 写入解析阴影命令。
func (e *Encoder) Shadow(s Shadow) {
	e.appendCmdHeader(OpShadow)
	e.appendF32(s.Bounds.X)
	e.appendF32(s.Bounds.Y)
	e.appendF32(s.Bounds.W)
	e.appendF32(s.Bounds.H)
	e.appendU32(uint32(s.Color))
	e.appendF32(s.Radii.TL)
	e.appendF32(s.Radii.TR)
	e.appendF32(s.Radii.BR)
	e.appendF32(s.Radii.BL)
	e.appendF32(s.BlurRadius)
	e.appendF32(s.Spread)
}

// Gradient 写入圆角线性渐变命令。
func (e *Encoder) Gradient(g Gradient) {
	e.appendCmdHeader(OpGradient)
	e.appendF32(g.Bounds.X)
	e.appendF32(g.Bounds.Y)
	e.appendF32(g.Bounds.W)
	e.appendF32(g.Bounds.H)
	e.appendU32(uint32(g.StartColor))
	e.appendU32(uint32(g.EndColor))
	e.appendF32(g.Radii.TL)
	e.appendF32(g.Radii.TR)
	e.appendF32(g.Radii.BR)
	e.appendF32(g.Radii.BL)
	e.appendF32(g.AngleRad)
	e.appendU32(uint32(g.Kind))
}

// Glyph 写入字形图集四边形命令。
func (e *Encoder) Glyph(g Glyph) {
	e.appendCmdHeader(OpGlyphRun)
	e.appendF32(g.Bounds.X)
	e.appendF32(g.Bounds.Y)
	e.appendF32(g.Bounds.W)
	e.appendF32(g.Bounds.H)
	e.appendF32(g.U0)
	e.appendF32(g.V0)
	e.appendF32(g.U1)
	e.appendF32(g.V1)
	e.appendU32(uint32(g.Color))
	e.appendU32(uint32(g.AtlasKind))
}

// Bytes 回写命令总数并返回编码完成的字节切片视图。
func (e *Encoder) Bytes() []byte {
	if len(e.buf) >= HeaderSize {
		binary.LittleEndian.PutUint32(e.buf[12:16], e.cmdCount)
	}
	return e.buf
}

func readF32(data []byte, off int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(data[off : off+4]))
}
