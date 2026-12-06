// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func peDependencies(data []byte) (uint16, []string, error) {
	f, e := pe.NewFile(bytes.NewReader(data))
	if e != nil {
		return 0, nil, e
	}
	defer f.Close()
	header, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return 0, nil, fmt.Errorf("64-bit PE required")
	}
	readRVA := func(address uint32, n uint64) ([]byte, error) {
		for _, section := range f.Sections {
			if uint64(address) >= uint64(section.VirtualAddress) && uint64(address)+n <= uint64(section.VirtualAddress)+uint64(section.Size) {
				offset := uint64(section.Offset) + uint64(address-section.VirtualAddress)
				if offset+n <= uint64(len(data)) {
					return data[offset : offset+n], nil
				}
			}
		}
		return nil, fmt.Errorf("invalid PE import RVA")
	}
	var libs []string
	addName := func(address uint32) error {
		var name []byte
		for i := uint32(0); i < 256; i++ {
			b, e := readRVA(address+i, 1)
			if e != nil {
				return e
			}
			if b[0] == 0 {
				v := strings.ToLower(string(name))
				if strings.ContainsAny(v, "/\\:") || !strings.HasSuffix(v, ".dll") {
					return fmt.Errorf("unsafe PE import: %s", v)
				}
				libs = append(libs, v)
				return nil
			}
			if b[0] > 127 {
				return fmt.Errorf("non-ASCII PE import")
			}
			name = append(name, b[0])
		}
		return fmt.Errorf("unterminated PE import")
	}
	// debug/pe.ImportedLibraries is a stub in the pinned Go runtime.
	for _, table := range []struct{ index, width, nameOffset uint32 }{{1, 20, 12}, {13, 32, 4}} {
		directory := header.DataDirectory[table.index]
		if directory.VirtualAddress == 0 {
			continue
		}
		terminated := false
		for i := uint32(0); i < 1024; i++ {
			if directory.Size != 0 && uint64(i+1)*uint64(table.width) > uint64(directory.Size) {
				return 0, nil, fmt.Errorf("PE import directory lacks terminator")
			}
			address := uint64(directory.VirtualAddress) + uint64(i)*uint64(table.width)
			if address > 1<<32-1 {
				return 0, nil, fmt.Errorf("PE import RVA overflow")
			}
			d, e := readRVA(uint32(address), uint64(table.width))
			if e != nil {
				return 0, nil, e
			}
			if bytes.Equal(d, make([]byte, table.width)) {
				terminated = true
				break
			}
			nameRVA := binary.LittleEndian.Uint32(d[table.nameOffset:])
			if table.index == 13 && binary.LittleEndian.Uint32(d)&1 == 0 {
				if uint64(nameRVA) < header.ImageBase {
					return 0, nil, fmt.Errorf("invalid delayed import address")
				}
				nameRVA = uint32(uint64(nameRVA) - header.ImageBase)
			}
			if e = addName(nameRVA); e != nil {
				return 0, nil, e
			}
		}
		if !terminated {
			return 0, nil, fmt.Errorf("PE import count exceeds limit")
		}
	}
	return f.Machine, libs, nil
}

func peInfo(p string) (uint16, []string, error) {
	data, e := os.ReadFile(p)
	if e != nil {
		return 0, nil, e
	}
	return peDependencies(data)
}

func uuid5MSI(name string) string {
	namespace, _ := hex.DecodeString("57e363d45f824cd9bd55b37566f07458")
	h := sha1.New()
	h.Write(namespace)
	h.Write([]byte(name))
	b := h.Sum(nil)[:16]
	b[6] = b[6]&15 | 80
	b[8] = b[8]&63 | 128
	return strings.ToUpper(fmt.Sprintf("{%x-%x-%x-%x-%x}", b[:4], b[4:6], b[6:8], b[8:10], b[10:]))
}

func msiVersion(version string) (string, bool, error) {
	m := regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([A-Za-z0-9.-]+))?$`).FindStringSubmatch(version)
	if m == nil {
		return "", false, fmt.Errorf("invalid native package version")
	}
	for i, limit := range []int{255, 255, 65535} {
		n, e := strconv.Atoi(m[i+1])
		if e != nil || n > limit {
			return "", false, fmt.Errorf("version exceeds Windows Installer limits")
		}
	}
	return strings.Join(m[1:4], "."), m[4] != "", nil
}

func peMachine(platform string) uint16 {
	if platform == "windows-arm64" {
		return 0xaa64
	}
	return 0x8664
}

func commandAt(cwd string, environment []string, program string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
	defer cancel()
	r, e := runProcess(ctx, cwd, environment, nil, program, args...)
	if e != nil {
		return nil, e
	}
	if r.code != 0 {
		return nil, fmt.Errorf("%s exited %d: %s", filepathBase(program), r.code, strings.TrimSpace(string(r.stderr)))
	}
	return r.stdout, nil
}
