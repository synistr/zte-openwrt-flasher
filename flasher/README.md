# ZTE2WRT

Cross-platform Go application for migrating the ZTE MF289F and MF286D to OpenWrt. It compiles to a single static binary for Linux, macOS, and Windows with zero external runtime dependencies.

Both the **ZTE MF289F** and **ZTE MF286D** are supported across carrier firmwares as long as the exact 20-partition flash layout, UBI setup, and raw FIT stock kernel checks pass. Confirmed on hardware with MF289F Vodafone DE B08 and [B11](https://github.com/synistr/zte-openwrt-flasher/issues/13#issuecomment-7873890027), and MF286D [TIM Italy B14](https://github.com/synistr/zte-openwrt-flasher/issues/18) and [Nordic B14](https://github.com/synistr/zte-openwrt-flasher/issues/1#issuecomment-7711742005) (the latter has a known modem firmware issue under OpenWrt). See the [compatibility table](../README.md#compatibility) for other models.

Examples use `zte2wrt`. For releases through v1.1.2, use the downloaded `mf289f-flasher` executable instead.

The embedded local Web UI automatically switches between German and English based on the browser language, with a manual "DE / EN" toggle in the header. For terminal-only use, `./zte2wrt wizard` provides the same guided 5-step workflow and strict gates directly in the CLI. It auto-detects German or English from your locale, and you can override that with `--lang en` or `--lang de`.

## Strict checks and workflow

- **Automatic stock root access:** Implements the shared ZTE factory-mode and chkSvr root transport directly in Go. If TCP 3535 is closed in normal mode (`fac_mode=0`), it enables factory mode automatically through the stock web API (`CHANGE_MODE`, over HTTPS if plain HTTP does not answer) without rebooting and waits for chkSvr to start. If the router rejects the MD5 request token, the tool retries with the SHA-256 token used by newer firmware. `zte2wrt factory-off` returns the router to normal mode. A read-only 0xe6 request reads `cr_version`, and `/proc/mtd` selects the exact MF289F or MF286D profile independently of carrier branding (while flagging the known MF286D Nordic B14 modem note). Opcode 0xd1 then runs a temporary root command and returns output through a short-lived random-token HTTP callback on the PC, or over TFTP if the stock firmware has no `curl`. No admin password, SSH server, Python, helper file, or persistent service is required on the router.
- **Device profiles and MTD checks:** Every stock and OpenWrt step checks all 20 static names, sizes, and erase sizes against exactly one profile. MF289F uses ART/rootfs on mtd9/mtd17; MF286D uses mtd1/mtd9. The MF297D profile has 25 partitions (256 MiB) and allows only the check, report and backup: `Installable` is false in [profile.go](internal/device/profile.go) while OpenWrt has no image. `TestImage` lets the command line accept an unreleased one (see [MF297D test](#mf297d-test)), the Web UI, the wizard and `stage1` still reject it. Its backup is read with `cat /dev/mtdN` over the root transport, because the stock firmware has neither `curl` nor `nanddump`. The flasher also requires ubi0 on that profile's rootfs partition and binds backup, initramfs, and sysupgrade identities together.
- **Strict FIT and rootfs verifier:** Requires raw FIT magic 0xd00dfeed, configuration `config@ap.dk04.1-c1`, load and entry address 0x80208000, supported legacy hashes with digest values that match the embedded payloads, and an embedded device tree identifying exactly `zte,mf289f` or `zte,mf286d`. Sysupgrade verification opens SquashFS and requires the release's installed package metadata plus critical boot, LAN, SSH, Wi-Fi, modem, and upgrade files. It rejects cross-model images, incomplete package sets, corrupt FIT payloads, sha256 FIT hashes, and external ramdisk-1 overlays.
- **Device support report for GitHub Issues:** If root access succeeds on an untested firmware or related ZTE model and a read-only partition or Stage 1 preflight guard rejects the layout, the Web UI, CLI wizard, and single-step commands automatically gather a sanitized, read-only Markdown report (saved as `device-support-report.md` in the workspace) with a one-click Copy button and GitHub issue link. It includes firmware, kernel, `/proc/mtd`, `ubinfo -a`, U-Boot banner, kernel FIT magic, hardware IDs, and available tools while excluding MAC addresses, IMEI, NVRAM, credentials, and raw ART calibration bytes. You can also generate one anytime via `zte2wrt report` or the **Create support report** button in Step 2.
- **Step 1, Images:** Lets you select MF289F or MF286D, choose the OpenWrt version, download official images with upstream sha256sums verification, build a custom sysupgrade via OpenWrt ASU, or upload local files. Custom ASU requests use the API's additive mode so the OpenWrt profile stays in place. The checksum-verified, release-native default and device packages from OpenWrt `profiles.json` become the required result set, and the returned rootfs is audited against that complete set before it can be selected. MF289F-only IRQ tuning is automatically disabled for MF286D.

  The default is OpenWrt 25.12.7. Earlier releases have a [known security hole in the web interface](https://github.com/openwrt/uhttpd/security/advisories/GHSA-788h-w5m4-j5xv). If you still choose 25.12.6 and ASU rejects the package selection with [`openwrt:section`](https://github.com/openwrt/asu/issues/1684), the flasher retries once using the full package name `libustream-mbedtls20201210` for `libustream-mbedtls`. The retry must pass all the usual checks and include that exact package. A successful build or a failed image check never triggers a retry.
- **Step 2, Full backup:** Automatically opens root access through chkSvr, detects the exact profile, dumps and double-checks all 20 partitions totaling 130 MiB, and audits the profile's U-Boot, ART, and rootfs role partitions.
- **Step 3, Temporary system.** The [Stage 1 script](../scripts/router_stage1_initramfs.sh) checks both stock UBI volumes and refuses to overwrite a previous RAM backup (exit 35). It reads the kernel back after writing, with up to three write attempts. If resizing fails or the write cannot be verified, it attempts rollback by restoring the original allocation first and then the saved kernel. A successful rollback (31) requires matching MD5, clean UBI flags, unchanged rootfs and a completed sync. Unconfirmed rollback (32), failed stock volume checks (33) or a failed final sync (34) block reboot.
- **Step 4, Permanent install.** The flasher compares SHA-256 with the confirmed image before and during upload. It checks the board, partition layout, UBI state and remote image before removing `ubi_rootfs`. A recognized procd handoff requires the commencement message, including for exit codes 10, 246, 137 and 143. A timeout leaves the outcome unconfirmed. Keep power connected and check the running system before retrying.
- **Step 5, Finish.** Verification checks the board, release, SquashFS, all three UBI volumes and the writable UBIFS data volume. The active root must be a writable overlay with its upper directory on that volume. Pending first-boot settings prevent a healthy result. Inactive radios produce a warning so an intentional Ethernet-only setup remains usable. The wizard and web UI compare the running release to the image used in the preceding installation. Standalone verification checks the current system without a previous target release. The MF289F tuning status checks the live IRQ and RPS masks.

All sysupgrade paths inspect the actual SquashFS, including local uploads and resumed installations. The verifier checks the release target and package manager, reads essential ARM programs, checks startup links for network services and requires the wireless and USB modules for the kernel selected by the FIT. A missing file, unreadable block or mismatch stops the installation. Custom builds that replace the expected OpenWrt services or change their layout may be rejected.

Both guided installers recheck the selected permanent image against its SHA-256 before Stage 1. The web UI requires the digest of each image for Stage 1 confirmation and the permanent image digest for Stage 2. Starting a replacement clears the preflight and any pending reboot approval, even when the download or upload fails. If the file changed or the workspace predates this digest, select the image again and repeat the preflight. Each execution consumes its preflight or inspection. Critical rollback holds stay in effect.

The initial router check has a 45-second limit. During automatic Stage 1 you can cancel this check until the protected write phase starts. The Stage 1 result stays visible after reboot. The reboot button expires before the request is sent, even if the response is lost. Detecting OpenWrt also clears the approval after a manual reboot.

Before removing the stock volume and again before starting sysupgrade, the web UI saves the expected board, release, image SHA-256 and pending step. A failed save stops the next command. If the application closes, reopen the same workspace and check the router state. Keep power connected. An unconfirmed step does not authorize an automatic retry. Never repeat a write solely because a connection dropped.

## Download or build and run

Pre-built static executables for Windows x64 and ARM64, macOS Apple Silicon and Intel, and Linux x86_64 and ARM64 are available alongside SHA256SUMS on the [GitHub Releases](https://github.com/synistr/zte-openwrt-flasher/releases/latest) page. Because the release binaries are unsigned, Windows SmartScreen and Windows Defender Firewall may prompt on first run — allow access on your **Private** network so the router's temporary HTTP callback can reach your PC. On macOS, run `xattr -d com.apple.quarantine ./zte2wrt-*` after verifying SHA256SUMS.

To build from source, Go 1.26.12 or newer is required. The exact minimum patch level is intentional: earlier Go 1.26 toolchains contain reachable standard-library vulnerabilities in the HTTP paths used by the flasher.

```bash
cd flasher
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o zte2wrt ./cmd/zte2wrt

# Browser workflow
./zte2wrt

# Guided terminal workflow with the same steps and safety gates
./zte2wrt wizard

# MF286D profile
./zte2wrt wizard --device mf286d
```

The `wizard` subcommand runs the same guided steps and strict gates as the Web UI directly in the terminal, covering image selection, automatic stock root access, the 20-partition backup, Stage 1, reboot handoff with SSH wait and retry, Stage 2, and post-install checks. Individual subcommands such as `root`, `backup`, `stage1`, `stage2`, and the offline verifiers are also available for scripting.

Choose the model independently of the carrier; the exact 20-partition flash layout decides compatibility. If the reported model or flash layout conflicts with the selected profile, installation stops before any write.

Use a separate backup folder for each physical router. Both backup writers check existing files against the manifest before resuming. If that check fails, keep the old folder and choose a fresh destination. The wizard uses the backup folder inside its workspace, so choose a new `--workdir` for a fresh capture. For an existing set of raw dumps without a manifest, use explicit offline verification before attempting a new capture.

For Stage 2, copy the resume command printed by the wizard. It includes the selected model and quotes the image path for a POSIX shell or Windows PowerShell. A standalone inspection with an image checks that the two models agree. Without an image it checks only the router.

Useful wizard options:

```bash
# Reuse local images and an existing verified backup
./zte2wrt wizard \
  --initramfs ./openwrt-25.12.7-ipq40xx-generic-zte_mf289f-initramfs-zImage.itb \
  --sysupgrade ./openwrt-25.12.7-custom-squashfs-sysupgrade.bin \
  --backup-dir ./backup-mtd00-mtd19

# Use a Buildroot initramfs with temporary setup Wi-Fi instead of Ethernet for Stage 2
./zte2wrt wizard --initramfs ./openwrt-25.12.7-ipq40xx-generic-zte_mf289f-initramfs-wifi-setup.itb

# Resume directly at Stage 2 (already booted in initramfs) or Step 5 (permanent OpenWrt)
./zte2wrt wizard --device mf289f --from stage2 --sysupgrade ./openwrt-25.12.7-custom-squashfs-sysupgrade.bin
./zte2wrt wizard --from postinstall

# Override stock callback and OpenWrt SSH settings when needed
./zte2wrt wizard --router 192.168.0.1 --local-ip 192.168.0.2 --ssh-host 192.168.1.1
```

For PCs without an Ethernet port, you can build a temporary setup-Wi-Fi initramfs using [prepare_initramfs_wifi_files.sh](../scripts/prepare_initramfs_wifi_files.sh) and [build-wifi-initramfs.yml](../.github/workflows/build-wifi-initramfs.yml) and pass it via `--initramfs`. The wizard verifies the local .itb image before use, including rejecting external ramdisk-1 overlays.

The server binds to loopback only at http://127.0.0.1:18289 by default, protects state-changing endpoints with a per-launch CSRF token and Origin check, and opens the Web UI in your browser.

### CLI options and commands

```bash
# Start Web UI on custom loopback address or workspace directory
./zte2wrt --addr 127.0.0.1:18289 --workdir ./mf289f-workspace --no-browser

# Run a root command directly on stock firmware through chkSvr (default command: id)
./zte2wrt root
./zte2wrt root 'uname -a; cat /proc/mtd'
./zte2wrt root --output mtd06.bin 'cat /dev/mtdblock6'

# Collect a read-only device support report for GitHub Issues
./zte2wrt report
./zte2wrt report --output device-support-report.md

# Keep the stock firmware: turn factory mode off again and close root access
./zte2wrt factory-off

# Create the complete backup automatically
./zte2wrt backup --dir ./backup-mtd00-mtd19

# Run the read-only Stage 1 check, or check and then execute with confirmation
./zte2wrt stage1 --image ./openwrt-25.12.7-ipq40xx-generic-zte_mf289f-initramfs-zImage.itb --backup-dir ./backup-mtd00-mtd19
./zte2wrt stage1 --mode execute --confirm --image ./openwrt-25.12.7-ipq40xx-generic-zte_mf289f-initramfs-zImage.itb --backup-dir ./backup-mtd00-mtd19

# Run the read-only Stage 2 initramfs check over SSH, or flash permanent OpenWrt with confirmation
./zte2wrt stage2 --image ./openwrt-25.12.7-custom-squashfs-sysupgrade.bin
./zte2wrt stage2 --mode execute --confirm --image ./openwrt-25.12.7-custom-squashfs-sysupgrade.bin

# Pure-Go offline verification commands
./zte2wrt verify-initramfs openwrt-25.12.7-ipq40xx-generic-zte_mf289f-initramfs-zImage.itb
./zte2wrt verify-sysupgrade openwrt-25.12.7-ipq40xx-generic-zte_mf289f-squashfs-sysupgrade.bin
./zte2wrt audit-backup ./backup-mtd00-mtd19
```

Flag summary:

- **`root`, `report`, `backup`, `stage1`, and `wizard`:** Accept `--router`, `--local-ip`, `--chk-port`, and `--timeout`.
- **`factory-off` command:** Accepts `--router` and `--chk-port`.
- **`wizard` command:** Also accepts `--device mf289f|mf286d`, `--workdir`, `--from`, `--lang`, local image and backup paths, and OpenWrt SSH settings.
- **`stage2` command:** Accepts `--mode`, `--image`, `--confirm`, `--ssh-host`, `--ssh-port`, `--ssh-user`, `--ssh-password`, and `--timeout`.
- **Language and networking:** Single-step CLI commands follow your system locale or `MF289F_LANG=en|de`. Your PC and router must be able to reach each other over the stock LAN. The `--local-ip` address is auto-detected normally, so set it explicitly only if multiple interfaces or a VPN are active, and make sure your firewall allows the temporary callback from the router. Stage 1 never reboots automatically.

The standalone Python helper [mf289f_root.py](../scripts/mf289f_root.py) offers the same auto-factory activation, non-blocking firmware warning, single-command transport, and source-IP/token callback checks for users who prefer a script. It connects directly by default and supports `--local-ip` plus an optional SSH relay via `--relay <ssh-host>`.

### MF297D test

The MF297D has no second firmware slot, so its first OpenWrt start happens without installing anything:

```bash
# Check the router, then start OpenWrt once and write mf297d-test.md
./zte2wrt try --image ./openwrt-qualcommax-ipq50xx-zte_mf297d-initramfs-uImage.itb
./zte2wrt try --image ./openwrt-qualcommax-ipq50xx-zte_mf297d-initramfs-uImage.itb --mode execute --confirm

# Repeat the hardware check on the running OpenWrt
./zte2wrt try --mode hardware

# Install permanently from the running OpenWrt
./zte2wrt stage2 --mode execute --confirm --image ./openwrt-qualcommax-ipq50xx-zte_mf297d-squashfs-sysupgrade.bin

# Staying on the stock firmware: delete the temporary OpenWrt from its free space
./zte2wrt try --mode remove
```

[router_try_start.sh](internal/trystart/router_try_start.sh) puts the image into free UBI space (`openwrt_try`) and a start command into the bootloader settings (`0:APPSBLENV`). The bootloader first erases these settings and checks that they are gone, then starts the image from memory. Without settings it falls back to its built-in `bootcmd=bootipq`, which starts the stock firmware, so cutting the power always leads back. The stock volumes are only replaced by `stage2`, which first tests writing to the flash. All of this is for the first test only: `TestImage`, `try` and [trystart](internal/trystart) go away once the model is `Installable`.

### Cross-compile binaries

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/zte2wrt-windows-amd64.exe ./cmd/zte2wrt
CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/zte2wrt-windows-arm64.exe ./cmd/zte2wrt
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/zte2wrt-darwin-arm64 ./cmd/zte2wrt
CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/zte2wrt-darwin-amd64 ./cmd/zte2wrt
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/zte2wrt-linux-amd64 ./cmd/zte2wrt
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/zte2wrt-linux-arm64 ./cmd/zte2wrt
```

### Tests

Install `squashfs-tools` on the test host. The tests use `mksquashfs` to create OpenWrt-style XZ filesystems with ARM filtering and boot symlinks. Release binaries use an embedded Go reader and need no external SquashFS tools.

```bash
go vet ./...
go test -race -v ./...
```

Test coverage across packages:

- **Stock root transport in internal/stockroot:** Emulates the exact 2049-byte request and 1025-byte response protocol, turns factory mode on and off via `CHANGE_MODE` with MD5 and SHA-256 tokens, flags untested builds with `VerifiedFirmware=false` instead of blocking, verifies binary output and hashes, and executes a real shell script with chunked curl output. Also covers the TFTP fallback, including lost and repeated packets, and the HTTPS fallback of the web API.
- **CLI and wizard in cmd/zte2wrt:** Covers the guided wizard flow, model-based layout detection and early mismatch checks across carrier builds, local Buildroot Wi-Fi initramfs selection, Stage 1 to Stage 2 wait and retry handoff, post-install settle retries, `--from` resume paths, safe abort before any Stage 1 write without confirmation, and `stage1` and `stage2` flag safety gates.
- **Device support report in internal/support:** Covers MAC and secret redaction, section parsing, Markdown formatting, prefilled GitHub issue URLs, and workspace file saving.
- **Stage 2 in internal/stage2** covers the order of OpenWrt image and platform checks, preflight failures that preserve stock, space before and after removal, and retry after a failed platform test.
- **One-time start in internal/trystart** covers the bootloader checks, the settings with their checksum, refusals before any write, and the hardware report without personal data.
- **Web UI API in internal/webui:** Covers the automatic root probe, manual and auto-triggered support reports on MTD mismatches, Stage 1 gates, execution results, and reboot authorization.
