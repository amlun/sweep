package scan

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash"
	"io"
	"math"
	"os"
	"slices"
)

const maxGGUFHeaderBytes = 16 << 20

var errGGUFFormat = errors.New("GGUF 结构不完整、分片或格式暂不支持，已保留")

type ggufSummary struct {
	digest [32]byte
	bytes  int64
}

type ggufHeaderReader struct {
	ctx    context.Context
	reader io.Reader
	digest hash.Hash
	bytes  int64
}

func (r *ggufHeaderReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if int64(len(p)) > maxGGUFHeaderBytes-r.bytes {
		return 0, errGGUFFormat
	}
	n, err := r.reader.Read(p)
	r.bytes += int64(n)
	r.digest.Write(p[:n])
	return n, err
}

func (r *ggufHeaderReader) u32() (uint32, error) {
	var value uint32
	err := binary.Read(r, binary.LittleEndian, &value)
	return value, err
}

func (r *ggufHeaderReader) u64() (uint64, error) {
	var value uint64
	err := binary.Read(r, binary.LittleEndian, &value)
	return value, err
}

func (r *ggufHeaderReader) text(keep bool) (string, error) {
	size, err := r.u64()
	if err != nil || size > 1<<20 {
		return "", errGGUFFormat
	}
	if !keep {
		_, err := io.CopyN(io.Discard, r, int64(size))
		return "", err
	}
	data := make([]byte, int(size))
	_, err = io.ReadFull(r, data)
	return string(data), err
}

func ggufValueWidth(kind uint32) int64 {
	switch kind {
	case 0, 1, 7:
		return 1
	case 2, 3:
		return 2
	case 4, 5, 6:
		return 4
	case 10, 11, 12:
		return 8
	}
	return 0
}

func (r *ggufHeaderReader) skipValue(kind uint32) error {
	if width := ggufValueWidth(kind); width != 0 {
		_, err := io.CopyN(io.Discard, r, width)
		return err
	}
	if kind == 8 {
		_, err := r.text(false)
		return err
	}
	if kind != 9 {
		return errGGUFFormat
	}
	element, err := r.u32()
	if err != nil {
		return err
	}
	count, err := r.u64()
	if err != nil || count > 1_000_000 {
		return errGGUFFormat
	}
	if width := ggufValueWidth(element); width != 0 {
		_, err := io.CopyN(io.Discard, r, int64(count)*width)
		return err
	}
	if element != 8 {
		return errGGUFFormat
	}
	for range count {
		if _, err := r.text(false); err != nil {
			return err
		}
	}
	return nil
}

func (r *ggufHeaderReader) unsigned(kind uint32) (uint64, error) {
	var value uint64
	switch kind {
	case 0:
		var v uint8
		err := binary.Read(r, binary.LittleEndian, &v)
		return uint64(v), err
	case 2:
		var v uint16
		err := binary.Read(r, binary.LittleEndian, &v)
		return uint64(v), err
	case 4:
		v, err := r.u32()
		return uint64(v), err
	case 10:
		value, err := r.u64()
		return value, err
	}
	return value, errGGUFFormat
}

// Tensor block facts come from the GGUF/GGML specification. Unknown encodings
// stay read-only until their dimensions and byte bounds can be verified.
func ggufTensorBlock(kind uint32) (uint64, uint64) {
	switch kind {
	case 0, 26:
		return 1, 4
	case 1, 25, 30:
		return 1, 2
	case 24:
		return 1, 1
	case 27, 28:
		return 1, 8
	case 2:
		return 32, 18
	case 3:
		return 32, 20
	case 6:
		return 32, 22
	case 7:
		return 32, 24
	case 8:
		return 32, 34
	case 9:
		return 32, 36
	case 10:
		return 256, 84
	case 11:
		return 256, 110
	case 12:
		return 256, 144
	case 13:
		return 256, 176
	case 14:
		return 256, 210
	case 15:
		return 256, 292
	}
	return 0, 0
}

// readGGUF checks bounded metadata, independent-file markers and every tensor
// range without reading multi-gigabyte tensor payloads.
func readGGUF(ctx context.Context, path string) (ggufSummary, os.FileInfo, error) {
	var summary ggufSummary
	if err := securePath(path); err != nil {
		return summary, nil, err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return summary, nil, err
	}
	if !before.Mode().IsRegular() || before.Size() < 24 {
		return summary, before, errGGUFFormat
	}
	f, err := os.Open(path)
	if err != nil {
		return summary, before, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !unchanged(before, opened) {
		return summary, before, errGGUFFormat
	}
	r := &ggufHeaderReader{ctx: ctx, reader: bufio.NewReader(io.LimitReader(f, maxGGUFHeaderBytes)), digest: sha256.New()}
	err = r.model(before.Size())
	summary.bytes = r.bytes
	copy(summary.digest[:], r.digest.Sum(nil))
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return summary, before, errors.Join(errGGUFFormat, err)
	}
	after, err := f.Stat()
	if err != nil || !unchanged(opened, after) {
		return summary, before, errGGUFFormat
	}
	return summary, before, nil
}

func (r *ggufHeaderReader) model(fileSize int64) error {
	magic, err := r.u32()
	if err != nil || magic != 0x46554747 {
		return errGGUFFormat
	}
	version, err := r.u32()
	if err != nil || version != 2 && version != 3 {
		return errGGUFFormat
	}
	tensors, err := r.u64()
	if err != nil || tensors == 0 || tensors > 100000 {
		return errGGUFFormat
	}
	metadata, err := r.u64()
	if err != nil || metadata == 0 || metadata > 100000 {
		return errGGUFFormat
	}
	alignment := uint64(32)
	keys := map[string]bool{}
	architecture := ""
	for range metadata {
		key, err := r.text(true)
		if err != nil || key == "" || keys[key] {
			return errGGUFFormat
		}
		keys[key] = true
		kind, err := r.u32()
		if err != nil {
			return err
		}
		switch key {
		case "general.architecture", "general.type":
			if kind != 8 {
				return errGGUFFormat
			}
			value, err := r.text(true)
			if err != nil || key == "general.type" && value != "model" {
				return errGGUFFormat
			}
			if key == "general.architecture" {
				architecture = value
			}
		case "general.alignment", "split.count", "split.no", "split.tensors.count":
			value, err := r.unsigned(kind)
			if err != nil {
				return err
			}
			switch key {
			case "general.alignment":
				if value == 0 || value > 4096 || value&(value-1) != 0 {
					return errGGUFFormat
				}
				alignment = value
			case "split.count":
				if value != 1 {
					return errGGUFFormat
				}
			case "split.no":
				if value != 0 {
					return errGGUFFormat
				}
			case "split.tensors.count":
				if value != tensors {
					return errGGUFFormat
				}
			}
		default:
			if err := r.skipValue(kind); err != nil {
				return err
			}
		}
	}
	if architecture == "" || architecture == "clip" {
		return errGGUFFormat
	}
	type tensorRange struct{ start, end uint64 }
	ranges := make([]tensorRange, 0, int(tensors))
	names := map[string]bool{}
	for range tensors {
		name, err := r.text(true)
		if err != nil || name == "" || names[name] {
			return errGGUFFormat
		}
		names[name] = true
		dimensions, err := r.u32()
		if err != nil || dimensions == 0 || dimensions > 4 {
			return errGGUFFormat
		}
		elements, first := uint64(1), uint64(0)
		for dimension := range dimensions {
			value, err := r.u64()
			if err != nil || value == 0 || elements > math.MaxUint64/value {
				return errGGUFFormat
			}
			if dimension == 0 {
				first = value
			}
			elements *= value
		}
		kind, err := r.u32()
		if err != nil {
			return err
		}
		block, size := ggufTensorBlock(kind)
		if block == 0 || first%block != 0 || elements/block > math.MaxInt64/size {
			return errGGUFFormat
		}
		length := elements / block * size
		offset, err := r.u64()
		if err != nil || offset%alignment != 0 || offset > math.MaxInt64-length {
			return errGGUFFormat
		}
		ranges = append(ranges, tensorRange{offset, offset + length})
	}
	slices.SortFunc(ranges, func(a, b tensorRange) int {
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		return 0
	})
	start := (uint64(r.bytes) + alignment - 1) / alignment * alignment
	end := uint64(0)
	for _, tensor := range ranges {
		if tensor.start < end || tensor.end > uint64(fileSize) || start > uint64(fileSize)-tensor.end {
			return errGGUFFormat
		}
		end = tensor.end
	}
	return nil
}
