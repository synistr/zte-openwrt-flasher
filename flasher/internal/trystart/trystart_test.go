package trystart

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/synistr/zte-openwrt-flasher/flasher/internal/backup"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/device"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/fit"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/testdata"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/transport"
)

const commands = "nand erase[.spread] [clean] off size\nnand read - addr off|partition size\n\x00" +
	"ubi part [part] [offset]\nubi read[vol] address volume [size]\x00itest\x00crc32\x00setenv\x00bootm\x00bootipq\x00"

// bootloader builds a stand-in with the help texts and built-in settings of a real U-Boot.
func bootloader(settings ...string) []byte {
	b := bytes.Repeat([]byte{0xff}, 0x140000)
	copy(b[0x100:], "\x7fELF\x00"+commands+"\x00\x01\x00"+strings.Join(settings, "\x00")+"\x00\x00")
	return b
}

var stockSettings = []string{"bootargs=console=ttyMSM0,115200n8", "bootcmd=bootipq", "bootdelay=2", "ipaddr=192.168.1.11"}

func settings(vars ...string) []byte {
	b := bytes.Repeat([]byte{0xff}, envPartitionSize)
	clear(b[:envSize])
	copy(b[4:], strings.Join(vars, "\x00"))
	binary.LittleEndian.PutUint32(b, crc32.ChecksumIEEE(b[4:envSize]))
	return b
}

func TestCheckBootloader(t *testing.T) {
	vars, err := CheckBootloader(bootloader(stockSettings...))
	if err != nil || strings.Join(vars, "|") != strings.Join(stockSettings, "|") {
		t.Fatalf("got %q, %v", vars, err)
	}
	for name, b := range map[string][]byte{
		"blank":           bytes.Repeat([]byte{0xff}, 0x140000),
		"no nand command": bytes.Replace(bootloader(stockSettings...), []byte("nand erase"), []byte("xxxx xxxxx"), 1),
		"other start":     bootloader("bootdelay=2", "bootcmd=bootm 0x44000000"),
		"two settings":    append(bootloader(stockSettings...), "\x00bootcmd=bootipq\x00\x00"...),
	} {
		if _, err := CheckBootloader(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBuildEnv(t *testing.T) {
	blankEnv := bytes.Repeat([]byte{0xff}, envPartitionSize)
	for name, tc := range map[string]struct {
		current []byte
		want    []string
	}{
		"built-in settings": {blankEnv, stockSettings},
		"saved settings":    {settings("bootcmd=bootipq", "owner=x"), []string{"bootcmd=bootipq", "owner=x"}},
	} {
		env, err := BuildEnv(tc.current, stockSettings)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(env) != envSize || binary.LittleEndian.Uint32(env) != crc32.ChecksumIEEE(env[4:]) {
			t.Fatalf("%s: wrong size or checksum", name)
		}
		got := string(bytes.TrimRight(env[4:], "\x00"))
		want := strings.Replace(strings.Join(tc.want, "\x00"), stockBoot, "bootcmd="+startCommand, 1)
		if got != want {
			t.Errorf("%s: got %q", name, got)
		}
	}

	damaged := settings(stockSettings...)
	damaged[100] ^= 1
	more := settings(stockSettings...)
	more[envSize] = 0
	for name, current := range map[string][]byte{
		"damaged":        damaged,
		"other layout":   more,
		"short":          blankEnv[:envSize],
		"changed start":  settings("bootcmd=bootm 0x44000000"),
		"no start":       settings("bootdelay=2"),
		"start twice":    settings("bootcmd=bootipq", "bootcmd=bootipq"),
		"one-time start": settings("bootcmd=" + startCommand),
	} {
		if _, err := BuildEnv(current, stockSettings); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The command must erase and check its own settings before anything else, and
// must always end in the stock firmware's start.
func TestStartCommandOrder(t *testing.T) {
	at := -1
	for _, step := range []string{"nand erase", "nand read", "crc32", "itest.l", "ubi part", "ubi read", "bootm"} {
		next := strings.Index(startCommand, step)
		if next <= at {
			t.Fatalf("%q is out of order", step)
		}
		at = next
	}
	if !strings.HasSuffix(startCommand, "; bootipq") || strings.Count(startCommand, "if ") != strings.Count(startCommand, "fi;") {
		t.Fatal("the stock start is not reached after a failure")
	}
	var sum [4]byte
	binary.LittleEndian.PutUint32(sum[:], crc32.ChecksumIEEE(bytes.Repeat([]byte{0xff}, envSize)))
	// U-Boot's crc32 stores big endian, itest.l reads little endian.
	if want := "784909b7"; !strings.Contains(startCommand, "0x"+want) || !bytes.Equal(sum[:], []byte{0x78, 0x49, 0x09, 0xb7}) {
		t.Fatalf("checksum of erased settings is %x", sum)
	}
}

type fakeRouter struct {
	run     func(cmd string) (string, int)
	uploads map[string][]byte
}

func (f *fakeRouter) Mode() string { return "fake" }
func (f *fakeRouter) Run(_ context.Context, cmd string) (*transport.ShellResult, error) {
	out, rc := f.run(cmd)
	return &transport.ShellResult{Stdout: out, ExitCode: rc}, nil
}
func (f *fakeRouter) Stream(ctx context.Context, cmd string, dst io.Writer) (*transport.ShellResult, error) {
	res, err := f.Run(ctx, cmd)
	_, _ = io.WriteString(dst, res.Stdout)
	return res, err
}
func (f *fakeRouter) UploadBytes(_ context.Context, data []byte, path string) (int64, string, string, error) {
	f.uploads[path] = data
	return int64(len(data)), md5Hex(data), "", nil
}
func (f *fakeRouter) UploadFile(ctx context.Context, local, path string, _ func(int64, int64)) (int64, string, string, error) {
	data, err := os.ReadFile(local)
	if err != nil {
		return 0, "", "", err
	}
	return f.UploadBytes(ctx, data, path)
}

func testBackup(t *testing.T, files map[string][]byte) (string, *backup.Manifest) {
	t.Helper()
	dir := t.TempDir()
	m := &backup.Manifest{DeviceID: device.MF297D, Partitions: map[string]backup.PartitionRecord{}}
	for mtd, data := range files {
		name := "mtd" + strings.Repeat("0", 5-len(mtd)) + strings.TrimPrefix(mtd, "mtd") + ".bin"
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		m.Partitions[mtd] = backup.PartitionRecord{File: name, MD5: md5Hex(data)}
	}
	return dir, m
}

func TestPrepareAndWrite(t *testing.T) {
	uboot := bootloader(stockSettings...)
	dir, saved := testBackup(t, map[string][]byte{
		"mtd11": uboot, "mtd12": uboot, "mtd16": {0x10, 0x20, 0x30, 0, 0, 0x0f, 0xff},
	})
	imagePath := filepath.Join(t.TempDir(), "image")
	if err := os.WriteFile(imagePath, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	image := &fit.InitramfsReport{Path: imagePath, DeviceID: device.MF297D, Size: 5, MD5: md5Hex([]byte("image"))}
	answer := map[string]string{"check": "CHECK_OK: fine\n", "write": "TRY_READY\n"}
	var calls []string
	r := &fakeRouter{uploads: map[string][]byte{}}
	r.run = func(cmd string) (string, int) {
		switch {
		case cmd == "cat /proc/mtd":
			return testdata.StockMF297DMTD, 0
		case cmd == "cat /dev/mtd10":
			return strings.Repeat("\xff", envPartitionSize), 0
		case strings.HasPrefix(cmd, "for n in"):
			return "eth0: 10:20:30:00:00:10\nath0: 12:20:30:00:00:11\nx: aa:bb:cc:dd:ee:ff\n", 0
		}
		mode := strings.Fields(cmd)[2]
		calls = append(calls, mode)
		if strings.HasPrefix(answer[mode], "FAIL") {
			return answer[mode], 1
		}
		return answer[mode], 0
	}

	s, err := Prepare(t.Context(), r, dir, saved, image)
	if err != nil {
		t.Fatal(err)
	}
	if want := "eth0: MAC=base+1\nath0: MAC=base+2-local\nx: MAC=other"; s.StockAddresses != want {
		t.Errorf("addresses: %q", s.StockAddresses)
	}
	if err := s.Write(t.Context(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	if string(r.uploads[remoteImage]) != "image" || !bytes.Equal(r.uploads[remoteEnv], s.env) || strings.Join(calls, " ") != "check write" {
		t.Errorf("wrong files or order: %v", calls)
	}

	answer["write"] = "Writing...\nFAIL: the image could not be verified\n"
	if err := s.Write(t.Context(), func(string) {}); err == nil || err.Error() != "the image could not be verified" {
		t.Errorf("write: %v", err)
	}
	answer["check"] = "FAIL: not enough space\n"
	if _, err := Prepare(t.Context(), r, dir, saved, image); err == nil || !strings.Contains(err.Error(), "not enough space") {
		t.Errorf("check: %v", err)
	}
	dir, saved = testBackup(t, map[string][]byte{
		"mtd11": uboot, "mtd12": bootloader("bootcmd=bootipq", "bootdelay=5"), "mtd16": make([]byte, 6),
	})
	if _, err := Prepare(t.Context(), r, dir, saved, image); err == nil || !strings.Contains(err.Error(), "different settings") {
		t.Errorf("different bootloaders: %v", err)
	}
	image.DeviceID = device.MF289F
	if _, err := Prepare(t.Context(), r, dir, saved, image); err == nil {
		t.Error("image of another model accepted")
	}
}

func TestCheckHardware(t *testing.T) {
	profile, _ := device.ByID(device.MF297D)
	files := map[string][]byte{}
	for _, p := range profile.Partitions {
		files[p.MTD] = []byte(p.MTD + "......")
	}
	files["mtd16"] = []byte{0x10, 0x20, 0x30, 0, 0, 0x0f}
	dir, saved := testBackup(t, files)
	output := func(env string, wrong string, body string) string {
		out := "ENV_MD5 " + env + "\n"
		for _, p := range profile.Partitions {
			sum := saved.Partitions[p.MTD].MD5
			if p.MTD == wrong {
				sum = md5Hex(nil)
			}
			out += "MTD_MD5 " + p.MTD + " " + sum + "\n"
		}
		return out + body + "== Kernel log\nusb 1-1: SerialNumber: ABC123\neth0 10:20:30:00:00:0f\n== End\n"
	}
	good := "== System\nrunning from memory\n== Network ports\nlan1: 1000 Mbit/s, 10:20:30:00:00:0f\nwan: no link, 10:20:30:00:00:10\n" +
		"== Wi-Fi\nphy0: 2.4 GHz, 10:20:30:00:00:11\nphy1: 5 GHz, 10:20:30:00:00:12\n== LTE modem\nPorts: /dev/cdc-wdm0\n\"imei\": 123456789012345\n"
	erased := md5Hex(bytes.Repeat([]byte{0xff}, envSize))
	var out string
	r := &fakeRouter{uploads: map[string][]byte{}, run: func(string) (string, int) { return out, 0 }}

	out = output(erased, "", good)
	h, err := CheckHardware(t.Context(), r, dir, saved)
	if err != nil || len(h.Problems) != 0 || h.Installed {
		t.Fatalf("got %+v, %v", h, err)
	}
	if all := h.Text + h.Log; strings.Contains(all, "10:20:30") || strings.Contains(all, "ABC123") || strings.Contains(all, "123456789012345") ||
		strings.Contains(all, "MTD_MD5") || !strings.Contains(h.Text, "wan: no link, MAC=base+1") || !strings.Contains(h.Log, "eth0 MAC=base+0") {
		t.Fatalf("personal data or wrong addresses:\n%s", all)
	}

	out = output("x", "mtd13", "== Network ports\nlan1: missing\n")
	if h, err = CheckHardware(t.Context(), r, dir, saved); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.Problems, "; "); got != "the start command is still in the bootloader settings; mtd13 (0:ART) differs from the backup; "+
		"no network port has a link; no 2.4 GHz Wi-Fi; no 5 GHz Wi-Fi; the LTE modem has no control port; not all network ports exist" {
		t.Errorf("problems: %s", got)
	}
	out = strings.TrimSuffix(output(erased, "", good), "== End\n")
	if _, err := CheckHardware(t.Context(), r, dir, saved); err == nil {
		t.Error("cut-off output accepted")
	}
}
