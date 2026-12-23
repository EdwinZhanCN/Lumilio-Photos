package main

import (
	"bytes"
	"debug/macho"
	"fmt"
)

// Load commands that name a library to load, or a directory to look in.
// LC_ID_DYLIB, a library's own name, is not one of them.
const (
	loadDylib     = 0xc
	loadWeakDylib = 0x80000018
	loadRpath     = 0x8000001c
	reexportDylib = 0x8000001f
	loadUpward    = 0x80000023
)

func readMachO(path string) (image, error) {
	f, err := macho.Open(path)
	if err != nil {
		return image{}, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	return loadCommands(f)
}

func loadCommands(f *macho.File) (image, error) {
	var img image
	for _, load := range f.Loads {
		raw := load.Raw()
		if len(raw) < 12 {
			continue
		}
		switch command := f.ByteOrder.Uint32(raw); command {
		case loadDylib, loadWeakDylib, reexportDylib, loadUpward, loadRpath:
			// The text starts at the offset that follows the command and its size.
			offset := f.ByteOrder.Uint32(raw[8:])
			if offset >= uint32(len(raw)) {
				return image{}, fmt.Errorf("load command %#x has no text", command)
			}
			text, _, _ := bytes.Cut(raw[offset:], []byte{0})
			if command == loadRpath {
				img.rpaths = append(img.rpaths, string(text))
			} else {
				img.loads = append(img.loads, string(text))
			}
		}
	}
	return img, nil
}
