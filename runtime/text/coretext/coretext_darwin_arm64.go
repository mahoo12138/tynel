//go:build darwin && arm64

package coretext

import (
	"math"
	"runtime"
	"sync"
	"unicode/utf16"
	"unsafe"

	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

const (
	kCTFontUIFontSystem            uintptr = 2
	kCTFontOrientationDefault      uintptr = 0
	kCTLineTruncationEnd           uintptr = 1
	kCTFontTraitColorGlyphs        uint32  = 1 << 13
	kCGImageAlphaNone              uintptr = 0
	kCGImageAlphaPremultipliedLast uintptr = 1
	kCGBitmapByteOrder32Little     uintptr = 2 << 12
	kCGImageAlphaPremultipliedFirst uintptr = 2
)

var (
	ctInitOnce sync.Once
	ctReady    bool

	symKCTFontAttributeName uintptr

	fnCFRelease       uintptr
	fnCFRetain        uintptr
	fnCFArrayGetCount uintptr
	fnCFArrayGetValue uintptr

	fnCTFontCreateUIFontForLanguage  uintptr
	fnCTFontCreateWithName           uintptr
	fnCTFontGetAscent                uintptr
	fnCTFontGetDescent               uintptr
	fnCTFontGetLeading               uintptr
	fnCTFontGetSymbolicTraits        uintptr
	fnCTFontGetBoundingRectsForGlyph uintptr
	fnCTFontDrawGlyphs               uintptr

	fnCTTypesetterCreateWithAttrStr  uintptr
	fnCTTypesetterSuggestLineBreak   uintptr
	fnCTTypesetterCreateLine         uintptr
	fnCTLineCreateWithAttrStr        uintptr
	fnCTLineCreateTruncatedLine      uintptr
	fnCTLineGetTypographicBounds     uintptr
	fnCTLineGetOffsetForStringIndex  uintptr
	fnCTLineGetGlyphRuns             uintptr
	fnCTRunGetGlyphCount             uintptr
	fnCTRunGetGlyphs                 uintptr
	fnCTRunGetPositions              uintptr
	fnCTRunGetAttributes             uintptr

	fnCGColorSpaceCreateDeviceGray   uintptr
	fnCGColorSpaceCreateDeviceRGB    uintptr
	fnCGColorSpaceRelease            uintptr
	fnCGBitmapContextCreate          uintptr
	fnCGContextSetGrayFillColor      uintptr
	fnCGContextScaleCTM              uintptr
	fnCGContextSetAllowsAntialiasing uintptr
	fnCGContextSetShouldSmoothFonts  uintptr
	fnCGContextRelease               uintptr
)

func ensureCoreText() bool {
	ctInitOnce.Do(func() {
		cf, err1 := ffi.Open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
		ct, err2 := ffi.Open("/System/Library/Frameworks/CoreText.framework/CoreText")
		cg, err3 := ffi.Open("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
		if err1 != nil || err2 != nil || err3 != nil {
			return
		}
		var err error
		must := func(h uintptr, name string) uintptr {
			if err != nil {
				return 0
			}
			var s uintptr
			s, err = ffi.Sym(h, name)
			return s
		}

		fnCFRelease = must(cf, "CFRelease")
		fnCFRetain = must(cf, "CFRetain")
		fnCFArrayGetCount = must(cf, "CFArrayGetCount")
		fnCFArrayGetValue = must(cf, "CFArrayGetValueAtIndex")

		symKCTFontAttributeName = must(ct, "kCTFontAttributeName")
		fnCTFontCreateUIFontForLanguage = must(ct, "CTFontCreateUIFontForLanguage")
		fnCTFontCreateWithName = must(ct, "CTFontCreateWithName")
		fnCTFontGetAscent = must(ct, "CTFontGetAscent")
		fnCTFontGetDescent = must(ct, "CTFontGetDescent")
		fnCTFontGetLeading = must(ct, "CTFontGetLeading")
		fnCTFontGetSymbolicTraits = must(ct, "CTFontGetSymbolicTraits")
		fnCTFontGetBoundingRectsForGlyph = must(ct, "CTFontGetBoundingRectsForGlyphs")
		fnCTFontDrawGlyphs = must(ct, "CTFontDrawGlyphs")

		fnCTTypesetterCreateWithAttrStr = must(ct, "CTTypesetterCreateWithAttributedString")
		fnCTTypesetterSuggestLineBreak = must(ct, "CTTypesetterSuggestLineBreak")
		fnCTTypesetterCreateLine = must(ct, "CTTypesetterCreateLine")
		fnCTLineCreateWithAttrStr = must(ct, "CTLineCreateWithAttributedString")
		fnCTLineCreateTruncatedLine = must(ct, "CTLineCreateTruncatedLine")
		fnCTLineGetTypographicBounds = must(ct, "CTLineGetTypographicBounds")
		fnCTLineGetOffsetForStringIndex = must(ct, "CTLineGetOffsetForStringIndex")
		fnCTLineGetGlyphRuns = must(ct, "CTLineGetGlyphRuns")
		fnCTRunGetGlyphCount = must(ct, "CTRunGetGlyphCount")
		fnCTRunGetGlyphs = must(ct, "CTRunGetGlyphs")
		fnCTRunGetPositions = must(ct, "CTRunGetPositions")
		fnCTRunGetAttributes = must(ct, "CTRunGetAttributes")

		fnCGColorSpaceCreateDeviceGray = must(cg, "CGColorSpaceCreateDeviceGray")
		fnCGColorSpaceCreateDeviceRGB = must(cg, "CGColorSpaceCreateDeviceRGB")
		fnCGColorSpaceRelease = must(cg, "CGColorSpaceRelease")
		fnCGBitmapContextCreate = must(cg, "CGBitmapContextCreate")
		fnCGContextSetGrayFillColor = must(cg, "CGContextSetGrayFillColor")
		fnCGContextScaleCTM = must(cg, "CGContextScaleCTM")
		fnCGContextSetAllowsAntialiasing = must(cg, "CGContextSetAllowsAntialiasing")
		fnCGContextSetShouldSmoothFonts = must(cg, "CGContextSetShouldSmoothFonts")
		fnCGContextRelease = must(cg, "CGContextRelease")

		ctReady = err == nil
	})
	return ctReady
}

func cfRelease(ref uintptr) {
	if ref != 0 {
		ffi.Call1(fnCFRelease, ref)
	}
}

func cfRetain(ref uintptr) uintptr {
	if ref != 0 {
		return ffi.Call1(fnCFRetain, ref)
	}
	return 0
}

type ctFontCacheKey struct {
	name     string
	sizeBits uint64
}

var (
	ctFontCacheMu sync.RWMutex
	ctFontCache   = map[ctFontCacheKey]uintptr{}
)

func getCachedCTFont(fontName string, size float64) uintptr {
	key := ctFontCacheKey{name: fontName, sizeBits: math.Float64bits(size)}
	ctFontCacheMu.RLock()
	cached := ctFontCache[key]
	ctFontCacheMu.RUnlock()
	if cached != 0 {
		return cached
	}
	font := createCTFont(fontName, size)
	if font == 0 {
		return 0
	}
	ctFontCacheMu.Lock()
	if existing := ctFontCache[key]; existing != 0 {
		ctFontCacheMu.Unlock()
		cfRelease(font)
		return existing
	}
	ctFontCache[key] = font
	ctFontCacheMu.Unlock()
	return font
}

func createCTFont(fontName string, size float64) uintptr {
	var f ffi.CallFrame
	if fontName == "" {
		f.Fn = fnCTFontCreateUIFontForLanguage
		f.X[0] = kCTFontUIFontSystem
		f.D[0] = ffi.Float64Bits(size)
		f.X[1] = 0
		ffi.Call(&f)
		return f.RetX0
	}
	nsName := objc.NSStringFromGo(fontName)
	f.Fn = fnCTFontCreateWithName
	f.X[0] = uintptr(nsName)
	f.D[0] = ffi.Float64Bits(size)
	f.X[1] = 0
	ffi.Call(&f)
	if f.RetX0 != 0 {
		return f.RetX0
	}
	// 指定字体不可用时回退系统默认字体
	return createCTFont("", size)
}

func ctFontMetric(fn, font uintptr) float64 {
	var f ffi.CallFrame
	f.Fn = fn
	f.X[0] = font
	ffi.Call(&f)
	return ffi.Float64FromBits(f.RetD0)
}

func createNSAttrString(text string, ctFont uintptr) objc.ID {
	fontKey := *(*uintptr)(unsafe.Pointer(symKCTFontAttributeName))
	dictCls := objc.ID(objc.GetClass("NSDictionary"))
	attrs := objc.Send(dictCls, objc.RegisterSelector("dictionaryWithObject:forKey:"), ctFont, fontKey)
	nsStr := objc.NSStringFromGo(text)
	attrCls := objc.ID(objc.GetClass("NSAttributedString"))
	alloc := objc.Send(attrCls, objc.RegisterSelector("alloc"))
	as := objc.Send(alloc, objc.RegisterSelector("initWithString:attributes:"), uintptr(nsStr), uintptr(attrs))
	return objc.Send(as, objc.RegisterSelector("autorelease"))
}

func layoutPlatform(text string, opts Options) *Layout {
	if !ensureCoreText() {
		return nil
	}
	utf16Units := utf16.Encode([]rune(text))
	totalUTF16 := len(utf16Units)

	var result *Layout
	objc.WithAutoreleasePool(func() {
		baseFont := getCachedCTFont(opts.FontName, opts.FontSize)
		if baseFont == 0 {
			return
		}

		defaultAsc := float32(ctFontMetric(fnCTFontGetAscent, baseFont))
		defaultDesc := float32(ctFontMetric(fnCTFontGetDescent, baseFont))
		defaultLead := float32(ctFontMetric(fnCTFontGetLeading, baseFont))
		defaultH := defaultAsc + defaultDesc + defaultLead
		if defaultH <= 0 {
			defaultH = float32(opts.FontSize * 1.2)
		}

		if totalUTF16 == 0 {
			result = &Layout{
				Text:     text,
				UTF16Len: 0,
				Width:    0,
				Height:   defaultH,
				Lines: []Line{{
					Index:       0,
					StartUTF16:  0,
					EndUTF16:    0,
					Y:           0,
					BaselineY:   defaultAsc,
					Ascent:      defaultAsc,
					Descent:     defaultDesc,
					Leading:     defaultLead,
					Height:      defaultH,
					CharOffsets: []float32{0},
				}},
				backend: "coretext",
			}
			return
		}

		attrStr := createNSAttrString(text, baseFont)
		ts := ffi.Call1(fnCTTypesetterCreateWithAttrStr, uintptr(attrStr))
		if ts == 0 {
			return
		}
		defer cfRelease(ts)

		retainedFonts := map[uintptr]struct{}{}
		fontKey := *(*uintptr)(unsafe.Pointer(symKCTFontAttributeName))
		selObjForKey := objc.RegisterSelector("objectForKey:")

		var lines []Line
		curY := float32(0)
		maxLineW := float32(0)
		startIdx := 0

		for startIdx < totalUTF16 {
			isLastAllowed := opts.MaxLines > 0 && len(lines) == opts.MaxLines-1
			var count int
			if opts.MaxWidth > 0 && !isLastAllowed {
				var f ffi.CallFrame
				f.Fn = fnCTTypesetterSuggestLineBreak
				f.X[0] = ts
				f.X[1] = uintptr(startIdx)
				f.D[0] = ffi.Float64Bits(opts.MaxWidth)
				ffi.Call(&f)
				count = int(f.RetX0)
				if count <= 0 {
					count = 1
				}
			} else if opts.MaxWidth > 0 && isLastAllowed && !opts.Ellipsis {
				var f ffi.CallFrame
				f.Fn = fnCTTypesetterSuggestLineBreak
				f.X[0] = ts
				f.X[1] = uintptr(startIdx)
				f.D[0] = ffi.Float64Bits(opts.MaxWidth)
				ffi.Call(&f)
				count = int(f.RetX0)
				if count <= 0 {
					count = 1
				}
			} else {
				// 无 MaxWidth 限制（或需要省略号截断的末行）：若存在显式换行符则在换行处切分
				count = totalUTF16 - startIdx
				if opts.MaxWidth <= 0 || !isLastAllowed || !opts.Ellipsis {
					for i := startIdx; i < totalUTF16; i++ {
						if utf16Units[i] == '\n' {
							count = i - startIdx + 1
							break
						}
					}
				}
			}
			if startIdx+count > totalUTF16 {
				count = totalUTF16 - startIdx
			}

			ctLine := ffi.Call3(fnCTTypesetterCreateLine, ts, uintptr(startIdx), uintptr(count))
			if ctLine == 0 {
				break
			}

			// 末行省略号截断
			if isLastAllowed && opts.Ellipsis && opts.MaxWidth > 0 {
				var asc0, desc0, lead0 float64
				var fW ffi.CallFrame
				fW.Fn = fnCTLineGetTypographicBounds
				fW.X[0] = ctLine
				fW.X[1] = uintptr(unsafe.Pointer(&asc0))
				fW.X[2] = uintptr(unsafe.Pointer(&desc0))
				fW.X[3] = uintptr(unsafe.Pointer(&lead0))
				ffi.Call(&fW)
				fullW := ffi.Float64FromBits(fW.RetD0)
				if fullW > opts.MaxWidth {
					ellAttr := createNSAttrString("…", baseFont)
					ellLine := ffi.Call1(fnCTLineCreateWithAttrStr, uintptr(ellAttr))
					if ellLine != 0 {
						var fT ffi.CallFrame
						fT.Fn = fnCTLineCreateTruncatedLine
						fT.X[0] = ctLine
						fT.D[0] = ffi.Float64Bits(opts.MaxWidth)
						fT.X[1] = kCTLineTruncationEnd
						fT.X[2] = ellLine
						ffi.Call(&fT)
						cfRelease(ellLine)
						if fT.RetX0 != 0 {
							cfRelease(ctLine)
							ctLine = fT.RetX0
						}
					}
				}
			}

			var asc, desc, lead float64
			var fB ffi.CallFrame
			fB.Fn = fnCTLineGetTypographicBounds
			fB.X[0] = ctLine
			fB.X[1] = uintptr(unsafe.Pointer(&asc))
			fB.X[2] = uintptr(unsafe.Pointer(&desc))
			fB.X[3] = uintptr(unsafe.Pointer(&lead))
			ffi.Call(&fB)
			lineW := float32(ffi.Float64FromBits(fB.RetD0))
			if asc <= 0 {
				asc = float64(defaultAsc)
			}
			if desc <= 0 {
				desc = float64(defaultDesc)
			}
			lineH := float32(asc + desc + lead)
			if lineH < defaultH {
				lineH = defaultH
			}

			endIdx := startIdx + count
			// 预计算行内每个 UTF-16 偏移对应的水平 X 坐标（供快速 HitTest / Selection）
			charOffsets := make([]float32, count+1)
			for i := 0; i <= count; i++ {
				var sec float64
				var fO ffi.CallFrame
				fO.Fn = fnCTLineGetOffsetForStringIndex
				fO.X[0] = ctLine
				fO.X[1] = uintptr(startIdx + i)
				fO.X[2] = uintptr(unsafe.Pointer(&sec))
				ffi.Call(&fO)
				charOffsets[i] = float32(ffi.Float64FromBits(fO.RetD0))
			}

			// 提取 CTRun 字形列表（含系统自动回退的 CJK / Emoji 字体）
			var glyphs []GlyphInfo
			runs := ffi.Call1(fnCTLineGetGlyphRuns, ctLine)
			if runs != 0 {
				runCount := int(ffi.Call1(fnCFArrayGetCount, runs))
				for ri := 0; ri < runCount; ri++ {
					run := ffi.Call2(fnCFArrayGetValue, runs, uintptr(ri))
					if run == 0 {
						continue
					}
					gCount := int(ffi.Call1(fnCTRunGetGlyphCount, run))
					if gCount <= 0 {
						continue
					}
					runFont := baseFont
					attrsDict := ffi.Call1(fnCTRunGetAttributes, run)
					if attrsDict != 0 {
						if f := uintptr(objc.Send(objc.ID(attrsDict), selObjForKey, fontKey)); f != 0 {
							runFont = f
						}
					}
					if _, seen := retainedFonts[runFont]; !seen {
						cfRetain(runFont)
						retainedFonts[runFont] = struct{}{}
					}
					traits := uint32(ffi.Call1(fnCTFontGetSymbolicTraits, runFont))
					isColor := (traits & kCTFontTraitColorGlyphs) != 0

					gIDs := make([]uint16, gCount)
					gPos := make([]objc.CGPoint, gCount)
					ffi.Call4(fnCTRunGetGlyphs, run, 0, 0, uintptr(unsafe.Pointer(&gIDs[0])))
					ffi.Call4(fnCTRunGetPositions, run, 0, 0, uintptr(unsafe.Pointer(&gPos[0])))
					runtime.KeepAlive(gIDs)
					runtime.KeepAlive(gPos)

					for gi := 0; gi < gCount; gi++ {
						glyphs = append(glyphs, GlyphInfo{
							FontRef:  runFont,
							FontID:   uint64(runFont),
							GlyphID:  uint32(gIDs[gi]),
							IsColor:  isColor,
							X:        float32(gPos[gi].X),
							Y:        float32(gPos[gi].Y),
							FontSize: float32(opts.FontSize),
						})
					}
				}
			}

			cfRelease(ctLine)

			lines = append(lines, Line{
				Index:       len(lines),
				StartUTF16:  startIdx,
				EndUTF16:    endIdx,
				Y:           curY,
				BaselineY:   curY + float32(asc),
				Ascent:      float32(asc),
				Descent:     float32(desc),
				Leading:     float32(lead),
				Width:       lineW,
				Height:      lineH,
				Glyphs:      glyphs,
				CharOffsets: charOffsets,
			})
			if lineW > maxLineW {
				maxLineW = lineW
			}
			curY += lineH
			startIdx = endIdx

			if opts.MaxLines > 0 && len(lines) >= opts.MaxLines {
				break
			}
		}

		fontsToRelease := make([]uintptr, 0, len(retainedFonts))
		for f := range retainedFonts {
			fontsToRelease = append(fontsToRelease, f)
		}
		result = &Layout{
			Text:     text,
			UTF16Len: totalUTF16,
			Width:    maxLineW,
			Height:   curY,
			Lines:    lines,
			backend:  "coretext",
			releaseFn: func() {
				for _, f := range fontsToRelease {
					cfRelease(f)
				}
			},
		}
	})
	return result
}

func rasterizeGlyph(backend string, g GlyphInfo, scale float32) ([]byte, int, int, float32, float32, error) {
	if backend != "coretext" || g.FontRef == 0 || !ensureCoreText() {
		bmp, w, h, bx, by := rasterizeFallbackGlyph(g, scale)
		return bmp, w, h, bx, by, nil
	}

	glyph := uint16(g.GlyphID)
	var bbox objc.CGRect
	ffi.Call5(
		fnCTFontGetBoundingRectsForGlyph,
		g.FontRef,
		kCTFontOrientationDefault,
		uintptr(unsafe.Pointer(&glyph)),
		uintptr(unsafe.Pointer(&bbox)),
		1,
	)
	runtime.KeepAlive(&glyph)

	if bbox.Size.Width <= 0.01 || bbox.Size.Height <= 0.01 {
		return nil, 0, 0, 0, 0, nil
	}

	// 计算物理像素位图尺寸（四周留 1px 抗锯齿余量）
	sc := float64(scale)
	minX := math.Floor(bbox.Origin.X*sc) - 1
	minY := math.Floor(bbox.Origin.Y*sc) - 1
	maxX := math.Ceil((bbox.Origin.X+bbox.Size.Width)*sc) + 1
	maxY := math.Ceil((bbox.Origin.Y+bbox.Size.Height)*sc) + 1
	w := int(maxX - minX)
	h := int(maxY - minY)
	if w <= 0 || h <= 0 {
		return nil, 0, 0, 0, 0, nil
	}

	var (
		bpp        int
		colorSpace uintptr
		bitmapInfo uintptr
	)
	if g.IsColor {
		bpp = 4
		colorSpace = ffi.Call0(fnCGColorSpaceCreateDeviceRGB)
		bitmapInfo = kCGBitmapByteOrder32Little | kCGImageAlphaPremultipliedFirst
	} else {
		bpp = 1
		colorSpace = ffi.Call0(fnCGColorSpaceCreateDeviceGray)
		bitmapInfo = kCGImageAlphaNone
	}
	if colorSpace == 0 {
		return nil, 0, 0, 0, 0, nil
	}
	defer ffi.Call1(fnCGColorSpaceRelease, colorSpace)

	pixels := make([]byte, w*h*bpp)
	var fCtx ffi.CallFrame
	fCtx.Fn = fnCGBitmapContextCreate
	fCtx.X[0] = uintptr(unsafe.Pointer(&pixels[0]))
	fCtx.X[1] = uintptr(w)
	fCtx.X[2] = uintptr(h)
	fCtx.X[3] = 8
	fCtx.X[4] = uintptr(w * bpp)
	fCtx.X[5] = colorSpace
	fCtx.X[6] = bitmapInfo
	ffi.Call(&fCtx)
	ctx := fCtx.RetX0
	if ctx == 0 {
		return nil, 0, 0, 0, 0, nil
	}
	defer ffi.Call1(fnCGContextRelease, ctx)

	ffi.Call2(fnCGContextSetAllowsAntialiasing, ctx, 1)
	ffi.Call2(fnCGContextSetShouldSmoothFonts, ctx, 0)

	// 缩放至 Retina 倍率
	var fScale ffi.CallFrame
	fScale.Fn = fnCGContextScaleCTM
	fScale.X[0] = ctx
	fScale.D[0] = ffi.Float64Bits(sc)
	fScale.D[1] = ffi.Float64Bits(sc)
	ffi.Call(&fScale)

	if !g.IsColor {
		var fGray ffi.CallFrame
		fGray.Fn = fnCGContextSetGrayFillColor
		fGray.X[0] = ctx
		fGray.D[0] = ffi.Float64Bits(1.0)
		fGray.D[1] = ffi.Float64Bits(1.0)
		ffi.Call(&fGray)
	}

	pos := objc.CGPoint{
		X: -minX / sc,
		Y: -minY / sc,
	}
	ffi.Call5(
		fnCTFontDrawGlyphs,
		g.FontRef,
		uintptr(unsafe.Pointer(&glyph)),
		uintptr(unsafe.Pointer(&pos)),
		1,
		ctx,
	)
	runtime.KeepAlive(pixels)
	runtime.KeepAlive(&pos)

	bearingX := float32(minX / sc)
	// CoreGraphics 原点在左下，顶边距离基线高度 = maxY / sc
	bearingY := float32(maxY / sc)
	return pixels, w, h, bearingX, bearingY, nil
}
