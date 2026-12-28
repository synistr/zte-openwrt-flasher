// Package device defines the exact flash and OpenWrt identities supported by
// the flasher. Profiles keep model-specific write targets out of shared code.
package device

import (
	"fmt"
	"strings"
)

const (
	MF289F = "mf289f"
	MF286D = "mf286d"
	MF297D = "mf297d"

	ExpectedLEBSize    = int64(126976)
	RootfsSize         = int64(0x1d00000)
	MinRootfsHeadroom  = int64(10 * 1024 * 1024)
	ExpectedTotalBytes = int64(136314880)
)

// PartitionSpec describes one static MTD partition in stock or OpenWrt.
type PartitionSpec struct {
	Index         int    `json:"index"`
	MTD           string `json:"partition"`
	File          string `json:"file"`
	ExpectedName  string `json:"expected_name"`
	AlternateName string `json:"alternate_name,omitempty"`
	OpenWrtName   string `json:"openwrt_name,omitempty"`
	ExpectedSize  int64  `json:"expected_size"`
	EraseSize     int64  `json:"erase_size"`
	IsNAND        bool   `json:"is_nand"`
	Critical      bool   `json:"critical"`
	// PlainRead is set where the stock firmware has no nanddump. A bad block
	// then holds whatever the chip returns instead of padding.
	PlainRead bool `json:"plain_read,omitempty"`
}

// DumpCmd returns the read-only backup command for this flash type.
func (p PartitionSpec) DumpCmd() string {
	if p.PlainRead {
		return "cat /dev/" + p.MTD
	}
	if p.IsNAND {
		return fmt.Sprintf("nanddump -q --bb=padbad /dev/%s", p.MTD)
	}
	return fmt.Sprintf("cat /dev/mtdblock%d", p.Index)
}

// Method is the backup manifest method for this flash type.
func (p PartitionSpec) Method() string {
	if p.PlainRead {
		return "mtd-char"
	}
	if p.IsNAND {
		return "nanddump-padbad-data-only"
	}
	return "mtdblock"
}

// Profile binds image identity to one exact partition layout.
type Profile struct {
	ID               string   `json:"id"`
	Model            string   `json:"model"`
	StockFirmware    string   `json:"stock_firmware"`
	TestedFirmwares  []string `json:"tested_firmwares,omitempty"`
	OpenWrtBoard     string   `json:"openwrt_board"`
	OpenWrtProfile   string   `json:"openwrt_profile"`
	FITCompatible    string   `json:"fit_compatible"`
	RootfsMTD        int      `json:"rootfs_mtd"`
	ARTMTD           int      `json:"art_mtd"`
	MacMTD           int      `json:"mac_mtd"`
	ConfigMTD        int      `json:"config_mtd"`
	WebMTD           int      `json:"web_mtd"`
	UBootMTD         int      `json:"uboot_mtd"`
	ExpectedModemUSB string   `json:"expected_modem_usb"`
	UBootVersion     string   `json:"uboot_version"`
	// Installable is false while OpenWrt has no image for the model. ZTE2WRT
	// then recognizes the router and backs it up, but rejects every image.
	Installable bool `json:"installable"`
	// TestImage is set while only an unreleased image exists. The command line
	// then accepts it for testing, the web UI and the wizard still don't.
	TestImage bool `json:"-"`
	// StreamBackup is set where the stock firmware has no curl. The root
	// transport then carries the dumps itself.
	StreamBackup bool            `json:"stream_backup,omitempty"`
	ARTOffsets   [][]int         `json:"-"` // Wi-Fi calibration, one entry per radio with its possible places
	Target       string          `json:"-"` // OpenWrt target of the images
	ARM64        bool            `json:"-"` // OpenWrt runs 64-bit programs
	FITConfig    string          `json:"-"` // configuration the bootloader starts
	LoadAddress  uint64          `json:"-"` // where the bootloader unpacks the kernel
	Volumes      []string        `json:"-"` // UBI volumes before Stage 2, which removes the last one
	Partitions   []PartitionSpec `json:"partitions"`
}

// TotalBytes is the exact size of a full backup.
func (p Profile) TotalBytes() int64 {
	var sum int64
	for _, spec := range p.Partitions {
		sum += spec.ExpectedSize
	}
	return sum
}

// Size returns the size of one partition, or 0 if the profile has no such index.
func (p Profile) Size(mtd int) int64 {
	for _, spec := range p.Partitions {
		if spec.Index == mtd {
			return spec.ExpectedSize
		}
	}
	return 0
}

// SpareVolume is the UBI volume that Stage 2 removes to make room.
func (p Profile) SpareVolume() string { return p.Volumes[len(p.Volumes)-1] }

// CheckImages rejects models that ZTE2WRT knows no image for at all.
func (p Profile) CheckImages() error {
	if p.TestImage {
		return nil
	}
	return p.CheckInstallable()
}

// CheckInstallable rejects models OpenWrt has no image for.
func (p Profile) CheckInstallable() error {
	if p.Installable {
		return nil
	}
	return fmt.Errorf("OpenWrt has no image for the %s yet, so ZTE2WRT can only identify and back it up", p.Model)
}

func part(index int, name string, size int64, nand, critical bool) PartitionSpec {
	eraseSize := int64(0x10000)
	if nand {
		eraseSize = 0x20000
	}
	return PartitionSpec{
		Index: index, MTD: fmt.Sprintf("mtd%d", index), File: fmt.Sprintf("mtd%02d.bin", index),
		ExpectedName: name, ExpectedSize: size, EraseSize: eraseSize, IsNAND: nand, Critical: critical,
	}
}

var mf289f = Profile{
	ID: MF289F, Model: "ZTE MF289F Ver.A(T2)", StockFirmware: "CR_VDFDEMF289FV1.0.0B08",
	TestedFirmwares: []string{
		"CR_VDFDEMF289FV1.0.0B08",
		"CR_VDFDEMF289FV1.0.0B11",
		"CR_VDFITMF289F1V1.0.0B10",
		"CR_VDFITMF289F1V1.0.0B15",
		"CR_PLMF289FV1.0.0B03",
	},
	OpenWrtBoard: "zte,mf289f", OpenWrtProfile: "zte_mf289f", FITCompatible: "zte,mf289f",
	RootfsMTD: 17, ARTMTD: 9, MacMTD: 10, ConfigMTD: 12, WebMTD: 16, UBootMTD: 6,
	ExpectedModemUSB: "19d2:1432",
	UBootVersion:     "U-Boot 2012.07", Installable: true,
	// 5 GHz runs inside the IPQ4019 on the T2 and on its own chip on the T1.
	ARTOffsets: [][]int{{0x1000}, {0x5000, 0x9000}},
	Target:     "ipq40xx/generic", FITConfig: "config@ap.dk04.1-c1", LoadAddress: 0x80208000,
	Volumes: []string{"kernel", "ubi_rootfs"},
	Partitions: []PartitionSpec{
		part(0, "0:SBL1", 0x040000, false, true),
		part(1, "0:MIBIB", 0x020000, false, true),
		part(2, "0:QSEE", 0x060000, false, true),
		part(3, "0:CDT", 0x010000, false, true),
		part(4, "0:DDRPARAMS", 0x010000, false, true),
		part(5, "0:APPSBLENV", 0x010000, false, true),
		part(6, "0:APPSBL", 0x0c0000, false, true),
		{Index: 7, MTD: "mtd7", File: "mtd07.bin", ExpectedName: "0:reserved1", AlternateName: "reserved1", ExpectedSize: 0x050000, EraseSize: 0x10000},
		part(8, "fota-flag", 0x0a0000, true, false),
		{Index: 9, MTD: "mtd9", File: "mtd09.bin", ExpectedName: "0:ART", OpenWrtName: "ART", ExpectedSize: 0x080000, EraseSize: 0x20000, IsNAND: true, Critical: true},
		part(10, "mac", 0x080000, true, true),
		part(11, "reserved2", 0x0c0000, true, false),
		part(12, "cfg-param", 0x400000, true, true),
		part(13, "log", 0x400000, true, false),
		part(14, "oops", 0x0a0000, true, false),
		part(15, "reserved3", 0x500000, true, false),
		part(16, "web", 0x800000, true, true),
		part(17, "rootfs", RootfsSize, true, true),
		part(18, "data", 0x1900000, true, false),
		part(19, "fota", 0x3200000, true, false),
	},
}

var mf286d = Profile{
	ID: MF286D, Model: "ZTE MF286D", StockFirmware: "Nordic_MF286D_B14",
	TestedFirmwares: []string{
		"Nordic_MF286D_B14",
		"CR_TIMITMF286DV1.0.0B14",
		"MF286D_Elisa1_B11",
		"Nordic_MF286D_B11",
	},
	OpenWrtBoard: "zte,mf286d", OpenWrtProfile: "zte_mf286d", FITCompatible: "zte,mf286d",
	RootfsMTD: 9, ARTMTD: 1, MacMTD: 2, ConfigMTD: 4, WebMTD: 8, UBootMTD: 18,
	ExpectedModemUSB: "19d2:1485",
	UBootVersion:     "U-Boot 2012.07", Installable: true, ARTOffsets: [][]int{{0x1000}, {0x5000}},
	Target: "ipq40xx/generic", FITConfig: "config@ap.dk04.1-c1", LoadAddress: 0x80208000,
	Volumes: []string{"kernel", "ubi_rootfs"},
	Partitions: []PartitionSpec{
		part(0, "fota-flag", 0x0a0000, true, false),
		{Index: 1, MTD: "mtd1", File: "mtd01.bin", ExpectedName: "0:ART", OpenWrtName: "ART", ExpectedSize: 0x080000, EraseSize: 0x20000, IsNAND: true, Critical: true},
		part(2, "mac", 0x080000, true, true),
		part(3, "reserved2", 0x0c0000, true, false),
		part(4, "cfg-param", 0x400000, true, true),
		part(5, "log", 0x400000, true, false),
		part(6, "oops", 0x0a0000, true, false),
		part(7, "reserved3", 0x500000, true, false),
		part(8, "web", 0x800000, true, true),
		part(9, "rootfs", RootfsSize, true, true),
		part(10, "data", 0x1900000, true, false),
		part(11, "fota", 0x3200000, true, false),
		part(12, "0:SBL1", 0x040000, false, true),
		part(13, "0:MIBIB", 0x020000, false, true),
		part(14, "0:QSEE", 0x060000, false, true),
		part(15, "0:CDT", 0x010000, false, true),
		part(16, "0:DDRPARAMS", 0x010000, false, true),
		part(17, "0:APPSBLENV", 0x010000, false, true),
		part(18, "0:APPSBL", 0x0c0000, false, true),
		part(19, "0:reserved1", 0x050000, false, false),
	},
}

func plainPart(index int, name string, size int64, critical bool) PartitionSpec {
	p := part(index, name, size, true, critical)
	p.PlainRead = true
	p.OpenWrtName = strings.ToLower(name)
	return p
}

// The layout, U-Boot version and modem come from the report in issue #27
// (Turkcell B18). Calibration starts at 0x1000 for the IPQ5018 radio and at
// 0x26800 for the QCN6122.
var mf297d = Profile{
	ID: MF297D, Model: "ZTE MF297D", StockFirmware: "CR_TKCTURMF297DV1.0.0B18",
	OpenWrtBoard: "zte,mf297d", OpenWrtProfile: "zte_mf297d", FITCompatible: "zte,mf297d",
	RootfsMTD: 21, ARTMTD: 13, MacMTD: 16, ConfigMTD: 17, WebMTD: 20, UBootMTD: 11,
	ExpectedModemUSB: "19d2:1485",
	UBootVersion:     "U-Boot 2016.01", StreamBackup: true, ARTOffsets: [][]int{{0x1000}, {0x26800}},
	TestImage: true, Target: "qualcommax/ipq50xx", ARM64: true, FITConfig: "config@mp03.3", LoadAddress: 0x41000000,
	Volumes: []string{"kernel", "wifi_fw", "bt_fw", "ubi_rootfs", "openwrt_try"},
	Partitions: []PartitionSpec{
		plainPart(0, "0:SBL1", 0x080000, true),
		plainPart(1, "0:MIBIB", 0x080000, true),
		plainPart(2, "0:BOOTCONFIG", 0x040000, true),
		plainPart(3, "0:BOOTCONFIG1", 0x040000, true),
		plainPart(4, "0:QSEE", 0x100000, true),
		plainPart(5, "0:QSEE_1", 0x100000, true),
		plainPart(6, "0:DEVCFG", 0x040000, true),
		plainPart(7, "0:DEVCFG_1", 0x040000, true),
		plainPart(8, "0:CDT", 0x040000, true),
		plainPart(9, "0:CDT_1", 0x040000, true),
		plainPart(10, "0:APPSBLENV", 0x080000, true),
		plainPart(11, "0:APPSBL", 0x140000, true),
		plainPart(12, "0:APPSBL_1", 0x140000, true),
		plainPart(13, "0:ART", 0x100000, true),
		plainPart(14, "0:TRAINING", 0x080000, true),
		plainPart(15, "fota-flag", 0x0a0000, false),
		plainPart(16, "mac", 0x080000, true),
		plainPart(17, "cfg-param", 0x1400000, true),
		plainPart(18, "log", 0x600000, false),
		plainPart(19, "oops", 0x0a0000, false),
		plainPart(20, "web", 0x800000, true),
		plainPart(21, "rootfs", 0x3a00000, true),
		plainPart(22, "openwrt_data", 0x200000, false),
		plainPart(23, "data", 0x3500000, false),
		plainPart(24, "fota", 0x6240000, false),
	},
}

// Profiles returns copies of all known profiles.
func Profiles() []Profile {
	return []Profile{clone(mf289f), clone(mf286d), clone(mf297d)}
}

func clone(p Profile) Profile {
	p.TestedFirmwares = append([]string(nil), p.TestedFirmwares...)
	p.Partitions = append([]PartitionSpec(nil), p.Partitions...)
	p.ARTOffsets = append([][]int(nil), p.ARTOffsets...)
	p.Volumes = append([]string(nil), p.Volumes...)
	return p
}

// ByID returns one supported profile.
func ByID(id string) (Profile, bool) {
	for _, p := range Profiles() {
		if p.ID == strings.TrimSpace(id) {
			return p, true
		}
	}
	return Profile{}, false
}

// ByOpenWrtBoard accepts either the comma or underscore board spelling.
func ByOpenWrtBoard(board string) (Profile, bool) {
	board = strings.TrimSpace(board)
	for _, p := range Profiles() {
		if board == p.OpenWrtBoard || board == p.OpenWrtProfile {
			return p, true
		}
	}
	return Profile{}, false
}

// ByStockFirmware selects only an exact supported stock build.
func ByStockFirmware(firmware string) (Profile, bool) {
	firmware = strings.TrimSpace(firmware)
	if firmware == "" {
		return Profile{}, false
	}
	for _, p := range Profiles() {
		if firmware == p.StockFirmware {
			return p, true
		}
		for _, tested := range p.TestedFirmwares {
			if firmware == tested {
				return p, true
			}
		}
	}
	return Profile{}, false
}

// CheckStockModel rejects positive evidence of a different model. Unrecognized
// firmware still needs the independent hardware and image checks.
func CheckStockModel(want, reported, firmware string) error {
	if reported != "" && reported != want {
		return fmt.Errorf("detected device is %s, selected device is %s", reported, want)
	}
	if p, ok := ByStockFirmware(firmware); ok && p.ID != want {
		return fmt.Errorf("stock firmware is for %s, selected device is %s", p.ID, want)
	}
	return nil
}
