package fit

import (
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"github.com/synistr/zte-openwrt-flasher/flasher/internal/device"
)

var kernelReleasePattern = regexp.MustCompile("Linux-([0-9]+[.][0-9]+[.][0-9]+[a-zA-Z0-9._+-]*)$")

// Package records alone cannot demonstrate that a client can get a lease or
// start an SSH session. Check the actual files and their boot-time wiring.
func verifyRootFiles(sq fs.FS, profile device.Profile, kernelDescription string) ([]string, error) {
	kernel := kernelReleasePattern.FindStringSubmatch(kernelDescription)
	if kernel == nil {
		return nil, fmt.Errorf("cannot determine kernel module directory from FIT description %q", kernelDescription)
	}
	var verified []string
	check := func(name string, executable bool, validate func([]byte) bool) error {
		info, err := fs.Stat(sq, name)
		if err != nil {
			return fmt.Errorf("required file %s is missing: %w", name, err)
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxFirmwareFileBytes ||
			(executable && info.Mode().Perm()&0100 == 0) {
			return fmt.Errorf("invalid required file %s (mode %v, size %d)", name, info.Mode(), info.Size())
		}
		f, err := sq.Open(name)
		if err != nil {
			return fmt.Errorf("open required file %s: %w", name, err)
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
		if err != nil || int64(len(data)) != info.Size() || !validate(data) {
			return fmt.Errorf("invalid or unreadable contents of required file %s", name)
		}
		verified = append(verified, name)
		return nil
	}

	programs, modules, loader := armProgram, armModule, "lib/ld-musl-armhf.so.1"
	if profile.ARM64 {
		programs, modules, loader = arm64Program, arm64Module, "lib/ld-musl-aarch64.so.1"
	}
	for _, name := range []string{
		"bin/busybox", "bin/ubus", "lib/libc.so", "sbin/init", "sbin/procd", "sbin/ubusd",
		"sbin/uci", "sbin/netifd", "sbin/uqmi", "usr/sbin/dropbear", "usr/sbin/dnsmasq", "usr/sbin/wpad",
	} {
		if err := check(name, true, programs); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"etc/preinit", "etc/rc.common", "sbin/wifi", "sbin/sysupgrade", "usr/libexec/validate_firmware_image"} {
		if err := check(name, true, startupScript); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"etc/inittab", "etc/config/dhcp", "etc/config/dropbear", "lib/upgrade/platform.sh"} {
		if err := check(name, false, nonempty); err != nil {
			return nil, err
		}
	}
	if err := check("etc/board.d/02_network", false, func(data []byte) bool {
		return bytes.Contains(data, []byte(profile.FITCompatible))
	}); err != nil {
		return nil, err
	}

	drivers := []string{"ath10k_core", "ath10k_pci"}
	firmware := []string{"ath10k/QCA4019/hw1.0/board-2.bin", "ath10k/QCA4019/hw1.0/firmware-5.bin"}
	switch profile.ID {
	case device.MF289F:
		firmware = append(firmware, "ath10k/QCA9984/hw1.0/board-2.bin", "ath10k/QCA9984/hw1.0/firmware-5.bin")
	case device.MF297D:
		drivers = []string{"ath11k", "ath11k_ahb"}
		firmware = []string{
			"ath11k/IPQ5018/hw1.0/board-2.bin", "ath11k/IPQ5018/hw1.0/q6_fw.mdt",
			"ath11k/QCN6122/hw1.0/board-2.bin", "ath11k/QCN6122/hw1.0/m3_fw.mdt",
		}
	}
	for _, mod := range append(drivers, "dwc3", "dwc3-qcom", "qmi_wwan", "option") {
		if err := check("lib/modules/"+kernel[1]+"/"+mod+".ko", false, modules); err != nil {
			return nil, err
		}
	}
	for _, file := range firmware {
		if err := check("lib/firmware/"+file, false, nonempty); err != nil {
			return nil, err
		}
	}

	checkLink := func(name, want string) error {
		info, err := fs.Stat(sq, name)
		if err != nil {
			return fmt.Errorf("missing required link %s: %w", name, err)
		}
		link, ok := info.(interface{ SymlinkPath() string })
		if !ok || info.Mode()&fs.ModeSymlink == 0 {
			return fmt.Errorf("expected symbolic link %s", name)
		}
		target := link.SymlinkPath()
		if target == "" {
			return fmt.Errorf("unreadable link %s", name)
		}
		if !path.IsAbs(target) {
			target = path.Join("/", path.Dir(name), target)
		}
		if path.Clean(target) != "/"+want {
			return fmt.Errorf("required link %s does not point to %s", name, want)
		}
		verified = append(verified, name)
		return nil
	}
	if err := checkLink("bin/sh", "bin/busybox"); err != nil {
		return nil, err
	}
	if err := checkLink(loader, "lib/libc.so"); err != nil {
		return nil, err
	}
	// The init priority can change across OpenWrt releases.
	for _, service := range []string{"boot", "network", "firewall", "dnsmasq", "dropbear", "wpad"} {
		script := "etc/init.d/" + service
		if err := check(script, true, startupScript); err != nil {
			return nil, err
		}
		links, err := fs.Glob(sq, "etc/rc.d/S[0-9][0-9]"+service)
		if err != nil || len(links) != 1 {
			return nil, fmt.Errorf("expected one startup link for %s in etc/rc.d", service)
		}
		if err := checkLink(links[0], script); err != nil {
			return nil, err
		}
	}
	return verified, nil
}

func nonempty(data []byte) bool {
	return len(bytes.Trim(data, "\x00 \t\r\n")) > 0
}

func startupScript(data []byte) bool {
	line, body, ok := strings.Cut(string(data), "\n")
	return ok && strings.HasPrefix(line, "#!") && strings.TrimSpace(body) != ""
}

func armProgram(data []byte) bool   { return program(data, elf.ELFCLASS32, elf.EM_ARM) }
func arm64Program(data []byte) bool { return program(data, elf.ELFCLASS64, elf.EM_AARCH64) }
func armModule(data []byte) bool    { return module(data, elf.ELFCLASS32, elf.EM_ARM) }
func arm64Module(data []byte) bool  { return module(data, elf.ELFCLASS64, elf.EM_AARCH64) }

func program(data []byte, class elf.Class, machine elf.Machine) bool {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil || f.Class != class || f.Data != elf.ELFDATA2LSB || f.Machine != machine ||
		(f.Type != elf.ET_DYN && f.Type != elf.ET_EXEC) {
		return false
	}
	executable := false
	for _, p := range f.Progs {
		if p.Off > uint64(len(data)) || p.Filesz > uint64(len(data))-p.Off {
			return false
		}
		if p.Type == elf.PT_LOAD && p.Flags&elf.PF_X != 0 && p.Filesz > 0 {
			executable = true
		}
	}
	return executable
}

func module(data []byte, class elf.Class, machine elf.Machine) bool {
	f, err := elf.NewFile(bytes.NewReader(data))
	return err == nil && f.Class == class && f.Data == elf.ELFDATA2LSB &&
		f.Machine == machine && f.Type == elf.ET_REL && f.Section(".text") != nil
}
