package showcase

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

// MaxSide bounds a picture's width and height, in pixels.
const MaxSide = 16384

var (
	pngHead = []byte("\x89PNG\r\n\x1a\n")
	errPNG  = errors.New("not a PNG picture")
)

// PNG checks an uploaded picture and keeps only what draws it: no comments,
// no times, nothing after its end. It returns the picture and its size.
func PNG(b []byte) (out []byte, w, h int, err error) {
	if !bytes.HasPrefix(b, pngHead) {
		return nil, 0, 0, errPNG
	}
	out = append(make([]byte, 0, len(b)), pngHead...)
	data := false
	for rest := b[len(pngHead):]; ; {
		if len(rest) < 12 {
			return nil, 0, 0, errPNG
		}
		n := int(binary.BigEndian.Uint32(rest))
		if n < 0 || n > len(rest)-12 {
			return nil, 0, 0, errPNG
		}
		kind, chunk := string(rest[4:8]), rest[:n+12]
		if crc32.ChecksumIEEE(rest[4:8+n]) != binary.BigEndian.Uint32(rest[8+n:]) {
			return nil, 0, 0, errPNG
		}
		switch kind {
		case "IHDR":
			if n != 13 || w != 0 {
				return nil, 0, 0, errPNG
			}
			w, h = int(binary.BigEndian.Uint32(rest[8:])), int(binary.BigEndian.Uint32(rest[12:]))
			if w < 1 || h < 1 || w > MaxSide || h > MaxSide {
				return nil, 0, 0, errors.New("the picture is too big")
			}
			out = append(out, chunk...)
		case "PLTE", "tRNS", "sRGB", "gAMA", "IDAT":
			if w == 0 {
				return nil, 0, 0, errPNG
			}
			data = data || kind == "IDAT"
			out = append(out, chunk...)
		case "IEND":
			if !data || n != 0 {
				return nil, 0, 0, errPNG
			}
			return append(out, chunk...), w, h, nil
		}
		rest = rest[n+12:]
	}
}
