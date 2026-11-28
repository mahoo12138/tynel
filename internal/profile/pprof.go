// Package profile 提供纯 Go、零第三方依赖的 `.pprof` 解码与 Tynel 源码热点归因。
package profile

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

const maxDecompressedBytes = 128 << 20 // 128 MiB 解压上限

// ValueType 描述样本列的度量名称与单位。
type ValueType struct {
	Type string `json:"type"`
	Unit string `json:"unit"`
}

// Function 描述 .pprof 函数表项。
type Function struct {
	ID         uint64
	Name       string
	SystemName string
	Filename   string
	StartLine  int64
}

// Line 描述样本栈帧中的一个内联/源码位置。
type Line struct {
	FunctionID uint64
	Line       int64
}

// Location 描述一个程序地址及其符号化后的行信息。
type Location struct {
	ID        uint64
	MappingID uint64
	Address   uint64
	Lines     []Line
}

// Mapping 描述一个二进制映像段映射。
type Mapping struct {
	ID       uint64
	Start    uint64
	Limit    uint64
	Offset   uint64
	Filename string
}

// Sample 描述单次采样的调用栈与各维度计数。
type Sample struct {
	LocationID []uint64
	Value      []int64
}

// Profile 是解码后的标准 pprof Profile 模型。
type Profile struct {
	SampleType        []ValueType
	Samples           []Sample
	Mappings          map[uint64]Mapping
	Locations         map[uint64]Location
	Functions         map[uint64]Function
	StringTable       []string
	TimeNanos         int64
	DurationNanos     int64
	PeriodType        ValueType
	Period            int64
	DefaultSampleType string
}

// DecodeFile 从磁盘读取（支持 gzip 或裸 protobuf）并解析 .pprof 文件。
func DecodeFile(path string) (*Profile, error) {
	if strings.TrimSpace(path) == "" {
		return nil, diagnostic.New(diagnostic.Usage, "profile.missing-file", "需要指定 .pprof 文件路径")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "profile.file-unreadable",
			"无法读取性能分析文件 %s", path).WithDetail(err.Error())
	}
	return DecodeBytes(raw)
}

// DecodeBytes 解析 gzip 压缩或未压缩的 pprof protobuf 字节流。
func DecodeBytes(raw []byte) (*Profile, error) {
	if len(raw) == 0 {
		return nil, diagnostic.New(diagnostic.Source, "profile.invalid", "性能分析文件为空")
	}
	payload := raw
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, diagnostic.New(diagnostic.Source, "profile.invalid",
				"性能分析文件 gzip 头损坏").WithDetail(err.Error())
		}
		defer zr.Close()
		decompressed, err := io.ReadAll(io.LimitReader(zr, maxDecompressedBytes+1))
		if err != nil {
			return nil, diagnostic.New(diagnostic.Source, "profile.invalid",
				"解压性能分析文件失败").WithDetail(err.Error())
		}
		if len(decompressed) > maxDecompressedBytes {
			return nil, diagnostic.New(diagnostic.Source, "profile.invalid",
				"性能分析文件解压后超过上限（128 MiB）")
		}
		payload = decompressed
	}
	if len(payload) == 0 {
		return nil, diagnostic.New(diagnostic.Source, "profile.invalid", "性能分析数据为空")
	}

	type rawValueType struct {
		typeIdx int64
		unitIdx int64
	}
	type rawMapping struct {
		id      uint64
		start   uint64
		limit   uint64
		offset  uint64
		fileIdx int64
	}
	type rawFunction struct {
		id        uint64
		nameIdx   int64
		sysIdx    int64
		fileIdx   int64
		startLine int64
	}

	var sampleTypes []rawValueType
	var rawSamples []Sample
	var rawMappings []rawMapping
	var rawLocs []Location
	var rawFuncs []rawFunction
	var strTable []string
	var timeNanos, durationNanos, period int64
	var periodType rawValueType
	var defaultSampleIdx int64
	var hasDefaultSample bool

	r := pbReader(payload)
	for len(r) > 0 {
		fieldNum, wireType, err := r.readTag()
		if err != nil {
			return nil, invalidProfile(err)
		}
		switch fieldNum {
		case 1: // SampleType
			msg, err := r.expectBytes(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			tIdx, uIdx, err := decodeValueType(msg)
			if err != nil {
				return nil, invalidProfile(err)
			}
			sampleTypes = append(sampleTypes, rawValueType{typeIdx: tIdx, unitIdx: uIdx})
		case 2: // Sample
			msg, err := r.expectBytes(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			s, err := decodeSample(msg)
			if err != nil {
				return nil, invalidProfile(err)
			}
			rawSamples = append(rawSamples, s)
		case 3: // Mapping
			msg, err := r.expectBytes(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			id, start, limit, offset, fileIdx, err := decodeMapping(msg)
			if err != nil {
				return nil, invalidProfile(err)
			}
			rawMappings = append(rawMappings, rawMapping{id, start, limit, offset, fileIdx})
		case 4: // Location
			msg, err := r.expectBytes(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			loc, err := decodeLocation(msg)
			if err != nil {
				return nil, invalidProfile(err)
			}
			rawLocs = append(rawLocs, loc)
		case 5: // Function
			msg, err := r.expectBytes(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			id, nameIdx, sysIdx, fileIdx, startLine, err := decodeFunction(msg)
			if err != nil {
				return nil, invalidProfile(err)
			}
			rawFuncs = append(rawFuncs, rawFunction{id, nameIdx, sysIdx, fileIdx, startLine})
		case 6: // StringTable
			sBytes, err := r.expectBytes(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			strTable = append(strTable, string(sBytes))
		case 9: // TimeNanos
			v, err := r.expectInt64(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			timeNanos = v
		case 10: // DurationNanos
			v, err := r.expectInt64(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			durationNanos = v
		case 11: // PeriodType
			msg, err := r.expectBytes(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			tIdx, uIdx, err := decodeValueType(msg)
			if err != nil {
				return nil, invalidProfile(err)
			}
			periodType = rawValueType{tIdx, uIdx}
		case 12: // Period
			v, err := r.expectInt64(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			period = v
		case 14: // DefaultSampleType
			v, err := r.expectInt64(wireType)
			if err != nil {
				return nil, invalidProfile(err)
			}
			defaultSampleIdx = v
			hasDefaultSample = true
		default:
			if err := r.skip(wireType); err != nil {
				return nil, invalidProfile(err)
			}
		}
	}

	if len(strTable) == 0 || strTable[0] != "" {
		return nil, diagnostic.New(diagnostic.Source, "profile.invalid",
			"性能分析文件缺少合法的 string_table[0] == \"\" 契约")
	}
	if len(sampleTypes) == 0 {
		return nil, diagnostic.New(diagnostic.Source, "profile.invalid",
			"性能分析文件缺少 sample_type 定义")
	}

	strAt := func(idx int64) (string, error) {
		if idx < 0 || idx >= int64(len(strTable)) {
			return "", fmt.Errorf("字符串表索引 %d 越界（表长 %d）", idx, len(strTable))
		}
		return strTable[idx], nil
	}

	p := &Profile{
		Samples:       rawSamples,
		Mappings:      make(map[uint64]Mapping, len(rawMappings)),
		Locations:     make(map[uint64]Location, len(rawLocs)),
		Functions:     make(map[uint64]Function, len(rawFuncs)),
		StringTable:   strTable,
		TimeNanos:     timeNanos,
		DurationNanos: durationNanos,
		Period:        period,
	}

	for _, vt := range sampleTypes {
		tName, err := strAt(vt.typeIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		uName, err := strAt(vt.unitIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		p.SampleType = append(p.SampleType, ValueType{Type: tName, Unit: uName})
	}
	if periodType.typeIdx != 0 || periodType.unitIdx != 0 {
		tName, err := strAt(periodType.typeIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		uName, err := strAt(periodType.unitIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		p.PeriodType = ValueType{Type: tName, Unit: uName}
	}
	if hasDefaultSample {
		defName, err := strAt(defaultSampleIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		p.DefaultSampleType = defName
	}

	for _, rm := range rawMappings {
		fn, err := strAt(rm.fileIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		p.Mappings[rm.id] = Mapping{
			ID:       rm.id,
			Start:    rm.start,
			Limit:    rm.limit,
			Offset:   rm.offset,
			Filename: fn,
		}
	}
	for _, rf := range rawFuncs {
		name, err := strAt(rf.nameIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		sysName, err := strAt(rf.sysIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		fileName, err := strAt(rf.fileIdx)
		if err != nil {
			return nil, invalidProfile(err)
		}
		p.Functions[rf.id] = Function{
			ID:         rf.id,
			Name:       name,
			SystemName: sysName,
			Filename:   fileName,
			StartLine:  rf.startLine,
		}
	}
	for _, loc := range rawLocs {
		p.Locations[loc.ID] = loc
	}
	for i, s := range p.Samples {
		if len(s.Value) != len(p.SampleType) {
			return nil, diagnostic.New(diagnostic.Source, "profile.invalid",
				"第 %d 个样本值的维度（%d）与 sample_type（%d）不符", i, len(s.Value), len(p.SampleType))
		}
	}
	return p, nil
}

func invalidProfile(err error) error {
	return diagnostic.New(diagnostic.Source, "profile.invalid",
		"性能分析文件格式损坏或不受支持").WithDetail(err.Error())
}

func decodeValueType(data []byte) (typeIdx, unitIdx int64, err error) {
	r := pbReader(data)
	for len(r) > 0 {
		fn, wt, err := r.readTag()
		if err != nil {
			return 0, 0, err
		}
		switch fn {
		case 1:
			typeIdx, err = r.expectInt64(wt)
		case 2:
			unitIdx, err = r.expectInt64(wt)
		default:
			err = r.skip(wt)
		}
		if err != nil {
			return 0, 0, err
		}
	}
	return typeIdx, unitIdx, nil
}

func decodeSample(data []byte) (Sample, error) {
	var s Sample
	r := pbReader(data)
	for len(r) > 0 {
		fn, wt, err := r.readTag()
		if err != nil {
			return Sample{}, err
		}
		switch fn {
		case 1: // LocationID (packed or unpacked uint64)
			vals, err := r.readRepeatedUint64(wt)
			if err != nil {
				return Sample{}, err
			}
			s.LocationID = append(s.LocationID, vals...)
		case 2: // Value (packed or unpacked int64)
			vals, err := r.readRepeatedInt64(wt)
			if err != nil {
				return Sample{}, err
			}
			s.Value = append(s.Value, vals...)
		default:
			if err := r.skip(wt); err != nil {
				return Sample{}, err
			}
		}
	}
	return s, nil
}

func decodeMapping(data []byte) (id, start, limit, offset uint64, fileIdx int64, err error) {
	r := pbReader(data)
	for len(r) > 0 {
		fn, wt, err := r.readTag()
		if err != nil {
			return 0, 0, 0, 0, 0, err
		}
		switch fn {
		case 1:
			id, err = r.expectUint64(wt)
		case 2:
			start, err = r.expectUint64(wt)
		case 3:
			limit, err = r.expectUint64(wt)
		case 4:
			offset, err = r.expectUint64(wt)
		case 5:
			fileIdx, err = r.expectInt64(wt)
		default:
			err = r.skip(wt)
		}
		if err != nil {
			return 0, 0, 0, 0, 0, err
		}
	}
	return id, start, limit, offset, fileIdx, nil
}

func decodeLocation(data []byte) (Location, error) {
	var loc Location
	r := pbReader(data)
	for len(r) > 0 {
		fn, wt, err := r.readTag()
		if err != nil {
			return Location{}, err
		}
		switch fn {
		case 1:
			loc.ID, err = r.expectUint64(wt)
		case 2:
			loc.MappingID, err = r.expectUint64(wt)
		case 3:
			loc.Address, err = r.expectUint64(wt)
		case 4:
			var sub []byte
			sub, err = r.expectBytes(wt)
			if err == nil {
				var ln Line
				ln, err = decodeLine(sub)
				if err == nil {
					loc.Lines = append(loc.Lines, ln)
				}
			}
		default:
			err = r.skip(wt)
		}
		if err != nil {
			return Location{}, err
		}
	}
	return loc, nil
}

func decodeLine(data []byte) (Line, error) {
	var ln Line
	r := pbReader(data)
	for len(r) > 0 {
		fn, wt, err := r.readTag()
		if err != nil {
			return Line{}, err
		}
		switch fn {
		case 1:
			ln.FunctionID, err = r.expectUint64(wt)
		case 2:
			ln.Line, err = r.expectInt64(wt)
		default:
			err = r.skip(wt)
		}
		if err != nil {
			return Line{}, err
		}
	}
	return ln, nil
}

func decodeFunction(data []byte) (id uint64, nameIdx, sysIdx, fileIdx, startLine int64, err error) {
	r := pbReader(data)
	for len(r) > 0 {
		fn, wt, err := r.readTag()
		if err != nil {
			return 0, 0, 0, 0, 0, err
		}
		switch fn {
		case 1:
			id, err = r.expectUint64(wt)
		case 2:
			nameIdx, err = r.expectInt64(wt)
		case 3:
			sysIdx, err = r.expectInt64(wt)
		case 4:
			fileIdx, err = r.expectInt64(wt)
		case 5:
			startLine, err = r.expectInt64(wt)
		default:
			err = r.skip(wt)
		}
		if err != nil {
			return 0, 0, 0, 0, 0, err
		}
	}
	return id, nameIdx, sysIdx, fileIdx, startLine, nil
}

type pbReader []byte

func (r *pbReader) readVarint() (uint64, error) {
	v, n := binary.Uvarint(*r)
	if n == 0 {
		return 0, fmt.Errorf("protobuf 数据意外截断")
	}
	if n < 0 {
		return 0, fmt.Errorf("protobuf varint 溢出")
	}
	*r = (*r)[n:]
	return v, nil
}

func (r *pbReader) readTag() (fieldNum int, wireType int, err error) {
	v, err := r.readVarint()
	if err != nil {
		return 0, 0, err
	}
	fieldNum = int(v >> 3)
	wireType = int(v & 0x7)
	if fieldNum <= 0 {
		return 0, 0, fmt.Errorf("protobuf 字段号 %d 非法", fieldNum)
	}
	return fieldNum, wireType, nil
}

func (r *pbReader) expectUint64(wt int) (uint64, error) {
	if wt != 0 {
		return 0, fmt.Errorf("期望 varint（0），收到 wire type %d", wt)
	}
	return r.readVarint()
}

func (r *pbReader) expectInt64(wt int) (int64, error) {
	v, err := r.expectUint64(wt)
	return int64(v), err
}

func (r *pbReader) expectBytes(wt int) ([]byte, error) {
	if wt != 2 {
		return nil, fmt.Errorf("期望 length-delimited（2），收到 wire type %d", wt)
	}
	n, err := r.readVarint()
	if err != nil {
		return nil, err
	}
	if n > uint64(len(*r)) {
		return nil, fmt.Errorf("长度前缀 %d 超出剩余字节 %d", n, len(*r))
	}
	b := (*r)[:n]
	*r = (*r)[n:]
	return b, nil
}

func (r *pbReader) readRepeatedUint64(wt int) ([]uint64, error) {
	if wt == 0 {
		v, err := r.readVarint()
		if err != nil {
			return nil, err
		}
		return []uint64{v}, nil
	}
	if wt != 2 {
		return nil, fmt.Errorf("repeated uint64 不支持 wire type %d", wt)
	}
	packed, err := r.expectBytes(2)
	if err != nil {
		return nil, err
	}
	sub := pbReader(packed)
	var out []uint64
	for len(sub) > 0 {
		v, err := sub.readVarint()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (r *pbReader) readRepeatedInt64(wt int) ([]int64, error) {
	raw, err := r.readRepeatedUint64(wt)
	if err != nil {
		return nil, err
	}
	out := make([]int64, len(raw))
	for i, v := range raw {
		out[i] = int64(v)
	}
	return out, nil
}

func (r *pbReader) skip(wt int) error {
	switch wt {
	case 0:
		_, err := r.readVarint()
		return err
	case 1:
		if len(*r) < 8 {
			return fmt.Errorf("64 位定长字段截断")
		}
		*r = (*r)[8:]
		return nil
	case 2:
		_, err := r.expectBytes(2)
		return err
	case 5:
		if len(*r) < 4 {
			return fmt.Errorf("32 位定长字段截断")
		}
		*r = (*r)[4:]
		return nil
	default:
		return fmt.Errorf("不支持的 protobuf wire type %d", wt)
	}
}
