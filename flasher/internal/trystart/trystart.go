package trystart

import (
	"bytes"
	"context"
	"crypto/md5"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/synistr/zte-openwrt-flasher/flasher/internal/backup"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/device"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/fit"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/support"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/transport"
)

//go:embed router_try_start.sh
var routerScript []byte

//go:embed openwrt_hardware.sh
var hardwareScript []byte

const (
	remoteScript = "/tmp/zte2wrt-try.sh"
	remoteImage  = "/tmp/openwrt-try.itb"
	remoteEnv    = "/tmp/openwrt-try.env"

	envMTD, ubootMTD, uboot1MTD = "mtd10", "mtd11", "mtd12"
)

// Router is a root connection that can also copy files.
type Router interface {
	transport.Runner
	transport.Uploader
}

func md5Hex(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

// Start is a checked but not yet written one-time start.
type Start struct {
	router Router
	image  *fit.InitramfsReport
	env    []byte
	args   string
	// StockAddresses lists the network interfaces of the stock firmware with
	// addresses relative to the router's own one.
	StockAddresses string
}

// Prepare checks the router, its bootloader and the free space. It writes
// nothing to the flash.
func Prepare(ctx context.Context, router Router, dir string, saved *backup.Manifest, image *fit.InitramfsReport) (*Start, error) {
	if saved.DeviceID != device.MF297D || image.DeviceID != device.MF297D {
		return nil, errors.New("the one-time start only exists for the ZTE MF297D")
	}
	layout := backup.ReadRouterLayout(ctx, router)
	if layout.Error != "" {
		return nil, errors.New(layout.Error)
	}
	if !layout.Match || layout.DeviceID != device.MF297D {
		return nil, fmt.Errorf("the router's partition table is not that of the MF297D (closest: %s, %d differences)", layout.Closest, len(layout.Diffs))
	}
	base, err := baseAddress(dir)
	if err != nil {
		return nil, err
	}
	var defaults []string
	for _, mtd := range []string{ubootMTD, uboot1MTD} {
		uboot, err := os.ReadFile(filepath.Join(dir, saved.Partitions[mtd].File))
		if err != nil {
			return nil, err
		}
		if mtd == uboot1MTD && blank(uboot) {
			continue // an unused second copy
		}
		vars, err := CheckBootloader(uboot)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mtd, err)
		}
		if defaults == nil {
			defaults = vars
		} else if strings.Join(vars, "\n") != strings.Join(defaults, "\n") {
			return nil, errors.New("the two bootloaders have different settings")
		}
	}

	var current bytes.Buffer
	res, err := router.Stream(ctx, "cat /dev/"+envMTD, &current)
	if err != nil {
		return nil, fmt.Errorf("read the bootloader settings: %w", err)
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("read the bootloader settings: exit %d", res.ExitCode)
	}
	s := &Start{router: router, image: image}
	if s.env, err = BuildEnv(current.Bytes(), defaults); err != nil {
		return nil, err
	}
	s.args = fmt.Sprintf("%d %s %s %s %s %s", image.Size, image.MD5, md5Hex(s.env), md5Hex(current.Bytes()),
		saved.Partitions[ubootMTD].MD5, saved.Partitions[uboot1MTD].MD5)

	if out, err := runScript(ctx, router, "check "+s.args); err != nil || !strings.Contains(out, "CHECK_OK") {
		return nil, fmt.Errorf("router check failed, nothing was written: %s", failure(out, err))
	}
	res, err = router.Run(ctx, `for n in /sys/class/net/*; do echo "${n##*/}: $(cat $n/address)"; done`)
	if err != nil {
		return nil, fmt.Errorf("read the network addresses: %w", err)
	}
	s.StockAddresses = hidePersonal(res.Stdout, base)
	return s, nil
}

// Write copies the image to the router and prepares the start. A restart then
// starts OpenWrt once.
func (s *Start) Write(ctx context.Context, onLog func(string)) error {
	onLog("Copying the image to the router's memory...")
	if _, sum, _, err := s.router.UploadFile(ctx, s.image.Path, remoteImage, nil); err != nil {
		return fmt.Errorf("copy the image: %w", err)
	} else if sum != s.image.MD5 {
		return errors.New("the image changed on disk after it was checked")
	}
	if _, _, _, err := s.router.UploadBytes(ctx, s.env, remoteEnv); err != nil {
		return fmt.Errorf("copy the bootloader settings: %w", err)
	}
	out, err := runScript(ctx, s.router, "write "+s.args)
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		onLog(line)
	}
	if err != nil || !strings.Contains(out, "TRY_READY") {
		return errors.New(failure(out, err))
	}
	return nil
}

// Remove deletes the temporary OpenWrt from the stock firmware's free space.
func Remove(ctx context.Context, router Router) error {
	if out, err := runScript(ctx, router, "remove"); err != nil || !strings.Contains(out, "REMOVED") {
		return errors.New(failure(out, err))
	}
	return nil
}

// runScript keeps the script's output in a file, so that a lost connection
// can't stop it halfway.
func runScript(ctx context.Context, router Router, args string) (string, error) {
	if _, _, _, err := router.UploadBytes(ctx, routerScript, remoteScript); err != nil {
		return "", fmt.Errorf("copy the script: %w", err)
	}
	res, err := router.Run(ctx, fmt.Sprintf(
		"sh %[1]s %[2]s </dev/null >%[1]s.log 2>&1; rc=$?; cat %[1]s.log; exit $rc", remoteScript, args))
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return res.Stdout, fmt.Errorf("exit %d", res.ExitCode)
	}
	return res.Stdout, nil
}

func failure(out string, err error) string {
	if _, msg, ok := strings.Cut(out, "FAIL: "); ok {
		return strings.TrimSpace(msg)
	}
	return strings.TrimSpace(fmt.Sprintf("%v %s", err, out))
}

// Wait returns once an MF297D with OpenWrt answers.
func Wait(ctx context.Context, router transport.Runner) error {
	for {
		tryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		res, err := router.Run(tryCtx, "cat /tmp/sysinfo/board_name")
		cancel()
		if err == nil && strings.TrimSpace(res.Stdout) == "zte,mf297d" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// Hardware is the result of a check on the running OpenWrt.
type Hardware struct {
	Text      string   // everything up to the kernel log
	Installed bool     // OpenWrt runs from the flash
	Log       string   // the kernel log
	Problems  []string // what doesn't work
}

// CheckHardware reads the state of ports, Wi-Fi and modem, and compares the
// flash content with the backup to prove that OpenWrt reads it correctly.
func CheckHardware(ctx context.Context, router Router, dir string, saved *backup.Manifest) (*Hardware, error) {
	base, err := baseAddress(dir)
	if err != nil {
		return nil, err
	}
	profile, _ := device.ByID(device.MF297D)
	args, want := envMTD, map[string]string{}
	for _, p := range profile.Partitions {
		// The settings are erased, the stock firmware writes to its
		// configuration, and rootfs holds the temporary OpenWrt.
		if p.Critical && p.MTD != envMTD && p.Index != profile.ConfigMTD && p.Index != profile.RootfsMTD {
			want[p.MTD] = saved.Partitions[p.MTD].MD5
			args += " " + p.MTD
		}
	}
	if _, _, _, err := router.UploadBytes(ctx, hardwareScript, remoteScript); err != nil {
		return nil, err
	}
	res, err := router.Run(ctx, "sh "+remoteScript+" "+args+" 2>&1")
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(strings.TrimSpace(res.Stdout), "== End") {
		return nil, errors.New("the hardware check ended early")
	}

	h := &Hardware{}
	problem := func(format string, args ...any) { h.Problems = append(h.Problems, fmt.Sprintf(format, args...)) }
	var text strings.Builder
	envErased := false
	for line := range strings.Lines(res.Stdout) {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[0] == "ENV_MD5":
			envErased = f[1] == md5Hex(bytes.Repeat([]byte{0xff}, envSize))
		case len(f) == 3 && f[0] == "MTD_MD5":
			if want[f[1]] == f[2] {
				delete(want, f[1])
			}
		default:
			text.WriteString(line)
		}
	}
	if !envErased {
		problem("the start command is still in the bootloader settings")
	}
	for _, p := range profile.Partitions {
		if _, differs := want[p.MTD]; differs {
			problem("%s (%s) differs from the backup", p.MTD, p.ExpectedName)
		}
	}
	h.Text, h.Log, _ = strings.Cut(hidePersonal(text.String(), base), "== Kernel log\n")
	h.Log = strings.TrimSuffix(h.Log, "== End")
	h.Installed = !strings.Contains(h.Text, "running from memory")
	for _, check := range []struct{ text, missing string }{
		{"Mbit/s", "no network port has a link"},
		{" 2.4 GHz", "no 2.4 GHz Wi-Fi"},
		{" 5 GHz", "no 5 GHz Wi-Fi"},
		{"/dev/cdc-wdm0", "the LTE modem has no control port"},
	} {
		if !strings.Contains(h.Text, check.text) {
			problem("%s", check.missing)
		}
	}
	if strings.Contains(h.Text, ": missing") {
		problem("not all network ports exist")
	}
	return h, nil
}

func baseAddress(dir string) (net.HardwareAddr, error) {
	data, err := os.ReadFile(filepath.Join(dir, "mtd16.bin"))
	if err != nil {
		return nil, err
	}
	if len(data) < 6 {
		return nil, errors.New("the backup of the mac partition is too short")
	}
	return net.HardwareAddr(data[:6]), nil
}

var (
	macRe    = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?::[0-9a-f]{2}){5}\b`)
	serialRe = regexp.MustCompile(`(SerialNumber: ).*|\b\d{14,20}\b`)
)

// hidePersonal replaces every address by its distance to the router's own one,
// which is all that a comparison with the stock firmware needs.
func hidePersonal(s string, base net.HardwareAddr) string {
	s = macRe.ReplaceAllStringFunc(s, func(text string) string {
		mac, err := net.ParseMAC(text)
		if err != nil {
			return "MAC"
		}
		tail := func(m net.HardwareAddr) int { return int(m[3])<<16 | int(m[4])<<8 | int(m[5]) }
		diff := tail(mac) - tail(base)
		if mac[0]&^2 != base[0]&^2 || mac[1] != base[1] || mac[2] != base[2] || diff < -32 || diff > 32 {
			return "MAC=other"
		}
		text = fmt.Sprintf("MAC=base%+d", diff)
		if mac[0] != base[0] {
			text += "-local"
		}
		return text
	})
	return support.SanitizeText(serialRe.ReplaceAllString(s, "${1}<hidden>"))
}
