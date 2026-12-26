// Package trystart lets the bootloader of the ZTE MF297D start a temporary
// OpenWrt once. The stock firmware stays installed and starts again after that.
package trystart

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"regexp"
)

const (
	envPartitionSize = 0x80000
	envSize          = 0x40000 // checksum and variables, the rest stays empty
	stockBoot        = "bootcmd=bootipq"
	volume           = "openwrt_try"
)

// startCommand erases the settings that contain it, checks that they are gone
// and only then starts the image. Every failure ends in the stock command.
//
//	0x780000 is the partition 0:APPSBLENV, 0x2cc0000 the partition rootfs.
//	0x784909b7 is the CRC-32 of 256 KiB of 0xff as crc32 stores it in memory.
const startCommand = "if nand erase 0x780000 0x40000; then " +
	"if nand read 0x43000000 0x780000 0x40000; then " +
	"if crc32 0x43000000 0x40000 0x43f00000; then " +
	"if itest.l *0x43f00000 == 0x784909b7; then " +
	"if setenv mtdids nand0=nand0; then " +
	"if setenv mtdparts 'mtdparts=nand0:0x3a00000@0x2cc0000(fs)'; then " +
	"if ubi part fs; then " +
	"if ubi read 0x44000000 " + volume + "; then " +
	"if setenv verify yes; then " +
	"bootm 0x44000000#config@mp03.3; " +
	"fi; fi; fi; fi; fi; fi; fi; fi; fi; bootipq"

var envVariable = regexp.MustCompile(`^[A-Za-z0-9_.]+=[ -~]*$`)

// CheckBootloader makes sure that a U-Boot has every command startCommand
// needs, and returns its built-in settings.
func CheckBootloader(uboot []byte) ([]string, error) {
	for _, want := range []string{
		"nand erase[.spread]", "nand read - addr", "ubi part ", "ubi read[vol] address volume",
		"itest\x00", "crc32\x00", "setenv\x00", "bootm\x00", "bootipq\x00",
	} {
		if !bytes.Contains(uboot, []byte(want)) {
			return nil, fmt.Errorf("the bootloader lacks a command (%q)", want)
		}
	}
	at := bytes.Index(uboot, []byte(stockBoot+"\x00"))
	if at < 0 || bytes.Contains(uboot[at+1:], []byte(stockBoot+"\x00")) {
		return nil, errors.New("the bootloader's built-in settings were not found")
	}
	// The settings are NUL-separated strings. Go back to the first one.
	start := at
	for start > 0 {
		prev := bytes.LastIndexByte(uboot[:start-1], 0) + 1
		if !envVariable.Match(uboot[prev : start-1]) {
			break
		}
		start = prev
	}
	end := bytes.Index(uboot[at:], []byte{0, 0})
	if end < 0 {
		return nil, errors.New("the bootloader's built-in settings have no end")
	}
	return variables(uboot[start : at+end])
}

func variables(data []byte) ([]string, error) {
	var vars []string
	names := make(map[string]bool)
	for _, raw := range bytes.Split(data, []byte{0}) {
		if !envVariable.Match(raw) {
			return nil, fmt.Errorf("unexpected bootloader setting %q", raw)
		}
		name, _, _ := bytes.Cut(raw, []byte("="))
		if names[string(name)] {
			return nil, fmt.Errorf("the bootloader setting %s exists twice", name)
		}
		names[string(name)] = true
		vars = append(vars, string(raw))
	}
	return vars, nil
}

func blank(b []byte) bool { return len(bytes.Trim(b, "\xff")) == 0 }

// BuildEnv returns settings that start the image once. current is the content
// of 0:APPSBLENV, defaults are the bootloader's built-in settings.
func BuildEnv(current []byte, defaults []string) ([]byte, error) {
	if len(current) != envPartitionSize || !blank(current[envSize:]) {
		return nil, errors.New("the bootloader settings have an unknown layout")
	}
	vars := defaults
	if !blank(current) {
		data := current[4:envSize]
		if binary.LittleEndian.Uint32(current) != crc32.ChecksumIEEE(data) {
			return nil, errors.New("the bootloader settings are damaged")
		}
		end := bytes.Index(data, []byte{0, 0})
		if end < 0 {
			return nil, errors.New("the bootloader settings have no end")
		}
		var err error
		if vars, err = variables(data[:end]); err != nil {
			return nil, err
		}
	}
	env := make([]byte, 4, envSize)
	found := false
	for _, v := range vars {
		if v == stockBoot {
			v, found = "bootcmd="+startCommand, true
		}
		env = append(append(env, v...), 0)
	}
	if !found {
		return nil, errors.New("the bootloader settings don't start the stock firmware with bootipq")
	}
	if len(env) >= envSize {
		return nil, errors.New("the bootloader settings are full")
	}
	env = env[:envSize]
	binary.LittleEndian.PutUint32(env, crc32.ChecksumIEEE(env[4:]))
	return env, nil
}
