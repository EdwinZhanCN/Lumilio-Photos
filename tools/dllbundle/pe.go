package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
)

// The tables that name the DLLs a program loads: at its start, and when it
// first calls one. An entry of each holds the address of a name.
var tables = []struct{ directory, entry, name int }{
	{pe.IMAGE_DIRECTORY_ENTRY_IMPORT, 20, 12},
	{pe.IMAGE_DIRECTORY_ENTRY_DELAY_IMPORT, 32, 4},
}

// imports lists the DLLs a 64-bit program or DLL loads. debug/pe has only the
// symbols, which leave out a DLL whose functions are all imported by number.
func imports(path string) ([]string, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	names, err := importsOf(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return names, nil
}

func importsOf(f *pe.File) ([]string, error) {
	header, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return nil, errors.New("not a 64-bit program")
	}
	var names []string
	for _, table := range tables {
		start := header.DataDirectory[table.directory].VirtualAddress
		if start == 0 {
			continue
		}
		entries, err := at(f, start)
		if err != nil {
			return nil, err
		}
		for ; ; entries = entries[table.entry:] {
			if len(entries) < table.entry {
				return nil, errors.New("an import table without an end")
			}
			address := binary.LittleEndian.Uint32(entries[table.name:])
			if address == 0 {
				break
			}
			text, err := at(f, address)
			if err != nil {
				return nil, err
			}
			name, _, _ := bytes.Cut(text, []byte{0})
			names = append(names, string(name))
		}
	}
	return names, nil
}

// at is the contents of the section from a virtual address on.
func at(f *pe.File, address uint32) ([]byte, error) {
	for _, section := range f.Sections {
		if address < section.VirtualAddress || address-section.VirtualAddress >= section.VirtualSize {
			continue
		}
		data, err := section.Data()
		if err != nil {
			return nil, err
		}
		if offset := address - section.VirtualAddress; offset < uint32(len(data)) {
			return data[offset:], nil
		}
	}
	return nil, fmt.Errorf("address %#x is in no section", address)
}
