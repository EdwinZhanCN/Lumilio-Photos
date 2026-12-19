package raw

import (
	"bytes"
	"errors"
	"io"
	"os"
)

const (
	headerBytes       = 1024
	maxHeaderPreview  = 20 << 20
	headerReadChunk   = 4096
	errNoHeaderJPEG   = "raw: no JPEG in file header"
	errHeaderJPEGSize = "raw: header JPEG too large"
)

// headerJPEG is the old server's own detection of an embedded preview: the
// first JPEG SOI within the first 1 KiB of the file, ended at the first EOI in
// that header, or - when the header holds no EOI - read on from the SOI until
// the JPEG's real end (legacy: raw_detector.go:142-233, 236-333). It is pure Go
// and does not depend on libraw.
func headerJPEG(r io.ReadSeeker) ([]byte, error) {
	head := make([]byte, headerBytes)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	head = head[:n]
	soi := bytes.Index(head, []byte{0xFF, 0xD8})
	if soi < 0 {
		return nil, errors.New(errNoHeaderJPEG)
	}
	if eoi := bytes.Index(head[soi:], []byte{0xFF, 0xD9}); eoi >= 0 {
		return head[soi : soi+eoi+2], nil
	}
	if _, err := r.Seek(int64(soi), io.SeekStart); err != nil {
		return nil, err
	}
	return readToEOI(r)
}

// readToEOI reads a JPEG from its SOI to its EOI, walking the marker segments
// so that an EOI inside an embedded thumbnail does not end it early.
func readToEOI(r io.Reader) ([]byte, error) {
	buf := make([]byte, headerReadChunk)
	data := make([]byte, 0, 1<<20)
	pos := 0
	for {
		n, err := r.Read(buf)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if n > 0 {
			data = append(data, buf[:n]...)
			end, bad := scanEOI(data, &pos)
			if bad {
				return nil, errors.New("raw: invalid JPEG SOI")
			}
			if end > 0 {
				return data[:end], nil
			}
		}
		if errors.Is(err, io.EOF) {
			return nil, errors.New("raw: EOF reached without finding JPEG EOI")
		}
		if len(data) > maxHeaderPreview {
			return nil, errors.New(errHeaderJPEGSize)
		}
	}
}

// scanEOI advances *pos through data and returns the length of the JPEG when
// its EOI was found (0 otherwise). bad is true when data does not start with
// SOI.
func scanEOI(data []byte, pos *int) (end int, bad bool) {
	p := *pos
	defer func() { *pos = p }()
	for p < len(data) {
		if p == 0 {
			if len(data) < 2 {
				return 0, false
			}
			if data[0] != 0xFF || data[1] != 0xD8 {
				return 0, true
			}
			p = 2
			continue
		}
		if data[p] != 0xFF {
			idx := bytes.IndexByte(data[p:], 0xFF)
			if idx == -1 {
				p = len(data)
				return 0, false
			}
			p += idx
		}
		if p+1 >= len(data) {
			return 0, false
		}
		marker := data[p+1]
		switch {
		case marker == 0xFF:
			p++
			continue
		case marker == 0x00:
			p += 2
			continue
		case marker == 0xD9:
			return p + 2, false
		case marker == 0xDA:
			if p+4 > len(data) {
				return 0, false
			}
			length := int(data[p+2])<<8 | int(data[p+3])
			if p+2+length > len(data) {
				return 0, false
			}
			p += 2 + length
			for p < len(data) {
				if data[p] != 0xFF {
					idx := bytes.IndexByte(data[p:], 0xFF)
					if idx == -1 {
						p = len(data)
						break
					}
					p += idx
				}
				if p+1 >= len(data) {
					break
				}
				next := data[p+1]
				if next == 0x00 || (next >= 0xD0 && next <= 0xD7) || next == 0xFF {
					if next == 0xFF {
						p++
					} else {
						p += 2
					}
					continue
				}
				break
			}
			continue
		case (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01:
			p += 2
			continue
		}
		if p+4 > len(data) {
			return 0, false
		}
		length := int(data[p+2])<<8 | int(data[p+3])
		if p+2+length > len(data) {
			return 0, false
		}
		p += 2 + length
	}
	return 0, false
}

// headerJPEGOf reads headerJPEG from the file at path.
func headerJPEGOf(path string) (data []byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return headerJPEG(f)
}
