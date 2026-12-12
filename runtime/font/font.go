// Package font 提供 @tynel/font 标准库的运行时桥接层，
// 将 Tynel 源码的文本排版、光标命中、选区计算与字形光栅化调用安全路由至 CoreText 与共享字形图集。
package font

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
	"github.com/Mahoo12138/tynel/runtime/text/coretext"
)

var (
	mu      sync.Mutex
	nextID  atomic.Int64
	layouts = map[int64]*coretext.Layout{}
)

// FontLayoutText 执行多行文本排版并返回不透明布局句柄。
func FontLayoutText(text, fontName string, fontSize, maxWidth float64, maxLines int64, ellipsis bool) int64 {
	lay := coretext.LayoutText(text, coretext.Options{
		FontName: fontName,
		FontSize: fontSize,
		MaxWidth: maxWidth,
		MaxLines: int(maxLines),
		Ellipsis: ellipsis,
	})
	if lay == nil {
		return 0
	}
	id := nextID.Add(1)
	mu.Lock()
	layouts[id] = lay
	mu.Unlock()
	return id
}

func getLayout(handle int64) *coretext.Layout {
	mu.Lock()
	defer mu.Unlock()
	return layouts[handle]
}

// FontLayoutDestroy 销毁文本布局句柄并释放底层 CoreText 字体引用。
func FontLayoutDestroy(handle int64) {
	mu.Lock()
	lay, ok := layouts[handle]
	if ok {
		delete(layouts, handle)
	}
	mu.Unlock()
	if ok && lay != nil {
		lay.Release()
	}
}

func FontLayoutBackend(handle int64) string {
	if lay := getLayout(handle); lay != nil {
		return lay.Backend()
	}
	return ""
}

func FontLayoutWidth(handle int64) float64 {
	if lay := getLayout(handle); lay != nil {
		return float64(lay.Width)
	}
	return 0
}

func FontLayoutHeight(handle int64) float64 {
	if lay := getLayout(handle); lay != nil {
		return float64(lay.Height)
	}
	return 0
}

func FontLayoutLineCount(handle int64) int64 {
	if lay := getLayout(handle); lay != nil {
		return int64(len(lay.Lines))
	}
	return 0
}

func FontLayoutHitTest(handle int64, x, y float64) int64 {
	if lay := getLayout(handle); lay != nil {
		return int64(lay.HitTest(float32(x), float32(y)))
	}
	return 0
}

func FontLayoutCaretX(handle, utf16Offset int64) float64 {
	if lay := getLayout(handle); lay != nil {
		return float64(lay.CaretRect(int(utf16Offset)).X)
	}
	return 0
}

func FontLayoutCaretY(handle, utf16Offset int64) float64 {
	if lay := getLayout(handle); lay != nil {
		return float64(lay.CaretRect(int(utf16Offset)).Y)
	}
	return 0
}

func FontLayoutCaretHeight(handle, utf16Offset int64) float64 {
	if lay := getLayout(handle); lay != nil {
		return float64(lay.CaretRect(int(utf16Offset)).H)
	}
	return 0
}

func FontLayoutSelectionCount(handle, startUTF16, endUTF16 int64) int64 {
	if lay := getLayout(handle); lay != nil {
		return int64(len(lay.SelectionRects(int(startUTF16), int(endUTF16))))
	}
	return 0
}

func selectionRectAt(handle, startUTF16, endUTF16, index int64) (scene.Rect, bool) {
	lay := getLayout(handle)
	if lay == nil || index < 0 {
		return scene.Rect{}, false
	}
	rects := lay.SelectionRects(int(startUTF16), int(endUTF16))
	if int(index) >= len(rects) {
		return scene.Rect{}, false
	}
	return rects[index], true
}

func FontLayoutSelectionX(handle, startUTF16, endUTF16, index int64) float64 {
	if r, ok := selectionRectAt(handle, startUTF16, endUTF16, index); ok {
		return float64(r.X)
	}
	return 0
}

func FontLayoutSelectionY(handle, startUTF16, endUTF16, index int64) float64 {
	if r, ok := selectionRectAt(handle, startUTF16, endUTF16, index); ok {
		return float64(r.Y)
	}
	return 0
}

func FontLayoutSelectionWidth(handle, startUTF16, endUTF16, index int64) float64 {
	if r, ok := selectionRectAt(handle, startUTF16, endUTF16, index); ok {
		return float64(r.W)
	}
	return 0
}

func FontLayoutSelectionHeight(handle, startUTF16, endUTF16, index int64) float64 {
	if r, ok := selectionRectAt(handle, startUTF16, endUTF16, index); ok {
		return float64(r.H)
	}
	return 0
}

// FontLayoutEmitGlyphs 将排版字形按需光栅化进共享图集，并将 OpGlyphRun 命令直接追加写入 Display List Bytes 缓冲。
// 返回追加写入的字形命令条数。
func FontLayoutEmitGlyphs(handle int64, displayList *rtbytes.Buffer, originX, originY float64, colorRgba int64, scale float64) int64 {
	lay := getLayout(handle)
	if lay == nil || displayList == nil {
		return 0
	}
	atlases := atlas.DefaultSet()
	glyphs, err := lay.EmitGlyphs(float32(originX), float32(originY), scene.RGBA(uint32(colorRgba)), float32(scale), atlases)
	if err != nil || len(glyphs) == 0 {
		return 0
	}

	const cmdBytes = scene.CmdHeaderSize + scene.GlyphPayloadSize
	var raw [cmdBytes]byte
	binary.LittleEndian.PutUint16(raw[0:2], uint16(scene.OpGlyphRun))
	binary.LittleEndian.PutUint16(raw[2:4], 0)

	for _, g := range glyphs {
		binary.LittleEndian.PutUint32(raw[4:8], math.Float32bits(g.Bounds.X))
		binary.LittleEndian.PutUint32(raw[8:12], math.Float32bits(g.Bounds.Y))
		binary.LittleEndian.PutUint32(raw[12:16], math.Float32bits(g.Bounds.W))
		binary.LittleEndian.PutUint32(raw[16:20], math.Float32bits(g.Bounds.H))
		binary.LittleEndian.PutUint32(raw[20:24], math.Float32bits(g.U0))
		binary.LittleEndian.PutUint32(raw[24:28], math.Float32bits(g.V0))
		binary.LittleEndian.PutUint32(raw[28:32], math.Float32bits(g.U1))
		binary.LittleEndian.PutUint32(raw[32:36], math.Float32bits(g.V1))
		binary.LittleEndian.PutUint32(raw[36:40], uint32(g.Color))
		binary.LittleEndian.PutUint32(raw[40:44], uint32(g.AtlasKind))
		displayList.AppendSlice(raw[:])
	}

	// 若目标缓冲已带合法 Display List 帧头且声明了非零命令数，则同步累加 cmdCount
	data := displayList.Data()
	if len(data) >= scene.HeaderSize && binary.LittleEndian.Uint32(data[0:4]) == scene.Magic {
		declared := binary.LittleEndian.Uint32(data[12:16])
		if declared > 0 {
			binary.LittleEndian.PutUint32(data[12:16], declared+uint32(len(glyphs)))
		}
	}
	return int64(len(glyphs))
}

func FontAtlasR8Count() int64 {
	return int64(atlas.DefaultSet().R8.Count())
}

func FontAtlasColorCount() int64 {
	return int64(atlas.DefaultSet().BGRA8.Count())
}

func FontAtlasRevision() int64 {
	s := atlas.DefaultSet()
	return int64(s.R8.Revision() + s.BGRA8.Revision())
}
