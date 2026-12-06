// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"strings"
	"unsafe"
)

const bridgeRegistryRoot = `Software\git-next\Bridges`
const msiRegistryRoot = `Software\git-next\MSI`

func recordedInstallRoot(platform string) string {
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, msiRegistryRoot+`\`+platform, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if e != nil {
		return ""
	}
	defer k.Close()
	root, _, _ := k.GetStringValue("InstallRoot")
	return root
}
func uninstallEntries(hint string) (record, error) {
	found := record{}
	for _, h := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			k, e := registry.OpenKey(h, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.READ|view)
			if e == registry.ErrNotExist {
				continue
			}
			if e != nil {
				return nil, e
			}
			names, e := k.ReadSubKeyNames(-1)
			if e != nil {
				k.Close()
				return nil, e
			}
			for _, name := range names {
				if !strings.HasPrefix(name, "{") {
					continue
				}
				sub, e := registry.OpenKey(k, name, registry.QUERY_VALUE)
				if e != nil {
					continue
				}
				display, _, _ := sub.GetStringValue("DisplayName")
				if strings.Contains(strings.ToLower(display), strings.ToLower(hint)) {
					version, _, _ := sub.GetStringValue("DisplayVersion")
					location, _, _ := sub.GetStringValue("InstallLocation")
					found[strings.ToUpper(name)] = record{"display_name": display, "version": version, "location": location}
				}
				sub.Close()
			}
			k.Close()
		}
	}
	return found, nil
}
func msiProductState(code string) int32 {
	p, e := windows.UTF16PtrFromString(code)
	if e != nil {
		return -2
	}
	state, _, _ := installer.NewProc("MsiQueryProductStateW").Call(uintptr(unsafe.Pointer(p)))
	return int32(state)
}

func msiRelatedProducts(upgrade string) ([]string, error) {
	key, e := windows.UTF16PtrFromString(upgrade)
	if e != nil {
		return nil, e
	}
	proc := installer.NewProc("MsiEnumRelatedProductsW")
	var products []string
	for index := uintptr(0); index < 10000; index++ {
		var code [39]uint16
		status, _, _ := proc.Call(uintptr(unsafe.Pointer(key)), 0, index, uintptr(unsafe.Pointer(&code[0])))
		if status == 259 {
			return products, nil
		}
		if status != 0 {
			return nil, fmt.Errorf("MsiEnumRelatedProductsW failed: %d", status)
		}
		products = append(products, windows.UTF16ToString(code[:]))
	}
	return nil, fmt.Errorf("MSI upgrade family enumeration exceeded bound")
}

type jobAccounting struct {
	User, Kernel, PeriodUser, PeriodKernel int64
	Faults, Total, Active, Terminated      uint32
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
