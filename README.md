# ZTE2WRT – OpenWrt Flasher for ZTE Routers

**Install OpenWrt over your local network without opening the case, soldering, or connecting a UART adapter.**

[Deutsche Version](README.de.md) · [Download latest release](https://github.com/synistr/zte-openwrt-flasher/releases/latest) · [Get started](#download-and-run) · [Report an issue](https://github.com/synistr/zte-openwrt-flasher/issues)

ZTE2WRT is a single OpenWrt installer for the ZTE LTE router family. The **MF289F** and **MF286D** are the first two models with device profiles.

Both routers have the same 20 flash partitions, numbered differently on each model. Each profile maps those partitions and identifies the right OpenWrt images for that model. The [five installation steps](#migration-overview) stay the same.

## Compatibility

Supported models work across carrier firmwares as long as the 20-partition flash layout matches. If your model isn't listed, you can [send a compatibility report](#help-add-support-for-another-zte-router) without flashing your router.

| Model | Status | What we know |
|---|---|---|
| ZTE MF289F | ✅ Supported | Confirmed on Vodafone DE [B08](https://github.com/synistr/zte-openwrt-flasher/issues/19) and [B11](https://github.com/synistr/zte-openwrt-flasher/issues/13#issuecomment-7873890027), Vodafone IT [B01](https://github.com/synistr/zte-openwrt-flasher/issues/29), [B10](https://github.com/synistr/zte-openwrt-flasher/issues/20) and [B15](https://github.com/synistr/zte-openwrt-flasher/issues/23), T-Mobile PL [B03](https://github.com/synistr/zte-openwrt-flasher/issues/22), and DNA Finland [B12](https://github.com/synistr/zte-openwrt-flasher/issues/33). Our own router is Ver.A T2; [T1](guides/01-hardware-mtd-and-backup.md) not yet confirmed. |
| ZTE MF286D | ✅ Supported | Confirmed on [TIM Italy B14](https://github.com/synistr/zte-openwrt-flasher/issues/18), [Elisa B11](https://github.com/synistr/zte-openwrt-flasher/issues/21), [Three UK B08](https://github.com/synistr/zte-openwrt-flasher/issues/34), [`CR_NTTPLMF286DV1.0.1B02`](https://github.com/synistr/zte-openwrt-flasher/issues/32), [Nordic B11](https://github.com/synistr/zte-openwrt-flasher/issues/24) and [Nordic B14](https://github.com/synistr/zte-openwrt-flasher/issues/1#issuecomment-7711742005); Nordic B14 has a known modem firmware issue. |
| ZTE MF297D | 🧪 Backup only | Root access confirmed on [Turkcell B18](https://github.com/synistr/zte-openwrt-flasher/issues/27#issuecomment-8076434921). ZTE2WRT recognizes the router and can back it up. OpenWrt has no image for it yet, so it can’t be installed. |
| MF297D1, MF289D, MF287 Pro, MF286C, MF282+ | 📋 [Submit report][device-report] | No profile yet. A read-only report helps add support. |
| MF287+, MF286R, MF286A, MF286 | ⚠️ Unsupported | Stock firmware lacks the root access method used by ZTE2WRT. |

[device-report]: https://github.com/synistr/zte-openwrt-flasher/issues/new?template=compatibility_report.yml

### Help add support for another ZTE router

We added the MF286D profile using the partition layout [shared by an owner](https://github.com/synistr/zte-openwrt-flasher/issues/1). A report from your router helps us see what we can reuse and where your model or firmware differs.

1. Download the [latest flasher](https://github.com/synistr/zte-openwrt-flasher/releases/latest).
2. Connect to the router through its stock LAN or Wi-Fi.
3. Run the read-only report:

   ```bash
   ./zte2wrt-* report
   ```

   On Windows:

   ```powershell
   .\zte2wrt-windows-amd64.exe report
   ```

   Add `--router 192.168.x.1` if the router is not at `192.168.0.1`.

   Or start ZTE2WRT without arguments. If the router check finds an unknown flash layout or gets no root access, the router screen offers **Report on GitHub** with the form already filled in. You can also create the report under **Details › Advanced options › Support report**. Routers without root access need the Web UI, because the `report` command needs the same access as the installer.
4. Paste the generated Markdown into the [compatibility report form][device-report].

> [!IMPORTANT]
> The `report` command never changes the firmware and automatically removes MAC addresses, IMEI data, credentials, and raw Wi-Fi calibration bytes. It does turn on the router's factory mode, which stays on until you [turn it off](#keeping-the-stock-firmware).

## Already running OpenWrt?

> [!WARNING]
> Update to OpenWrt 25.12.7 or later. Earlier releases, including the 25.12.6 that ZTE2WRT installed by default up to v1.2.4, let [anyone who can reach the web interface run commands as root](https://github.com/openwrt/uhttpd/security/advisories/GHSA-788h-w5m4-j5xv) without a password.

In LuCI, open **System → Attended Sysupgrade**, or run `owut upgrade` over SSH. Both keep your settings and packages.

## Download and run

Download the executable for your operating system and `SHA256SUMS` from the [latest release](https://github.com/synistr/zte-openwrt-flasher/releases/latest). You don’t need the stock admin password or an SSH server on the router.

In the Web UI or with the wizard’s `--device` option, select the exact model printed on your router’s label. The same profile applies regardless of your carrier or SIM card.

### Windows

Double-click `zte2wrt-windows-amd64.exe`, or start the terminal wizard from PowerShell:

```powershell
.\zte2wrt-windows-amd64.exe wizard
```

### Linux and macOS

```bash
chmod +x zte2wrt-*
./zte2wrt-*          # Guided browser UI
./zte2wrt-* wizard   # Guided terminal workflow
```

<p align="center">
  <img src="assets/webui-en.png" alt="ZTE2WRT Web UI" width="760">
</p>

### What the flasher automates

- Stock firmware detection and factory-mode activation
- Temporary root access through the stock `chkSvr` service
- Backup and verification of all 20 flash partitions
- Offline FIT, SquashFS, and U-Boot compatibility checks
- Temporary OpenWrt installation with a stock kernel backup in RAM
- Permanent OpenWrt installation
- Optional four-core IRQ and RPS tuning on the MF289F

## Before flashing

> [!CAUTION]
> Keep the router powered on during installation. If it can no longer boot, recovery may require opening the case and using a 3.3 V UART adapter.

ZTE2WRT checks the exact 20-partition flash layout, UBI setup, and stock kernel format against the MF289F and MF286D profiles regardless of carrier branding, and stops before writing if the layout differs.

- Internet access is needed during Step 1 to download and prepare the OpenWrt images.
- Use Ethernet after Stage 1 unless you prepared the optional [setup Wi-Fi image](scripts/prepare_initramfs_wifi_files.sh) for the MF289F.
- The flasher creates and verifies a backup of all 20 partitions before writing.
- Keep a separate backup folder for each physical router. If existing files cannot be verified against the manifest, keep them and choose a fresh folder. A model match alone cannot identify an individual router.
- The flasher checks the partition table, UBI attachment, backup, and images against the selected profile before writing. A matching partition table alone cannot establish bootloader compatibility.
- If the kernel volume resize fails or the write cannot be verified, Stage 1 attempts rollback from RAM and reports the result.

## Migration overview

```text
1. Prepare images
   Download and verify the official initramfs
   Prepare and verify the standard or custom sysupgrade image

2. Inspect and back up
   Enable factory mode
   Detect the firmware and partition layout
   Back up and verify all 20 flash partitions

3. Boot temporary OpenWrt
   Back up the stock kernel in RAM
   Write the temporary image and read it back to verify it
   Allow up to three write attempts

4. Install permanent OpenWrt
   Connect to 192.168.1.1
   Check Wi-Fi and the modem
   Install the prepared sysupgrade image

5. Finish setup
   Set the root password
   Configure QMI LTE
   Optionally apply four-core performance tuning on the MF289F
   Save an OpenWrt configuration backup
```

The [flasher guide](flasher/README.md) covers both profiles. The [manual installation guide](guides/02-openwrt-installation.md) uses MF289F images and partition numbers.

## How stock root access works

The flasher uses functionality already present in the stock ZTE firmware.

1. It enables factory mode through the stock `CHANGE_MODE` Web API.
2. It reads the firmware version through `chkSvr` on TCP port 3535.
3. It uses the stock `0xd1` command handler to fetch and execute a temporary script as root.
4. A short-lived HTTP listener returns the output and closes immediately afterward. If the stock firmware has no `curl`, the script and output travel over TFTP instead.
5. Nothing is installed persistently on the stock firmware.

### Keeping the stock firmware

Factory mode stays on after a restart and gives anyone on your network root access through port 3535. If you decide not to install OpenWrt, turn it off again:

```bash
./zte2wrt-* factory-off
```

Add `--router 192.168.x.1` if the router is not at `192.168.0.1`. In the Web UI, the button is under **Details › Advanced options › Keep the stock firmware**.

Firmware decompilation and live installs confirm this chain on regional MF289F builds such as Vodafone DE B08 and B11, Vodafone IT, and T-Mobile PL, as well as MF286D builds such as TIM Italy, Elisa, and Nordic.

Technical details are documented in the [installation guide](guides/02-openwrt-installation.md).

<details>
<summary><strong>First-run operating-system notes</strong></summary>

### Windows

Verify `SHA256SUMS`, then select **More info → Run anyway** if SmartScreen appears.

Allow the flasher on the **Private** network when Windows Firewall asks. The router must be able to reach the temporary callback listener on the computer.

### macOS

Verify `SHA256SUMS`, then remove the downloaded-file quarantine flag:

```bash
xattr -d com.apple.quarantine ./zte2wrt-*
```

### Linux

Temporarily allow callbacks from the router if a firewall is active:

```bash
sudo ufw allow from 192.168.0.1
```

Remove the rule after installation:

```bash
sudo ufw delete allow from 192.168.0.1
```

</details>

<details>
<summary><strong>Build from source</strong></summary>

Go 1.26 or newer is required.

```bash
cd flasher
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o zte2wrt ./cmd/zte2wrt
```

All commands and development details are documented in the [flasher README](flasher/README.md).

</details>

## Recovery essentials

- Stage 1 confirms rollback with exit code 31 and the complete `ROLLBACK_VERIFIED_OK` message.
- If rollback is unconfirmed (32), the stock volume checks fail (33), or the final sync fails (34), keep the router powered on and follow the on-screen instructions before rebooting.
- There is currently no automated OpenWrt-to-stock restoration tool.
- Keep the entire backup private. It contains device-specific calibration, MAC addresses and credentials.
- The ART, MAC and configuration partitions are mtd9, mtd10 and mtd12 on the MF289F, and mtd1, mtd2 and mtd4 on the MF286D.

For serial recovery, see the OpenWrt UART and TFTP guides for the [MF289F](https://openwrt.org/toh/zte/mf289f) and [MF286D](https://openwrt.org/toh/zte/mf286d).

## Documentation

- [Hardware, partitions, and backup](guides/01-hardware-mtd-and-backup.md)
- [Manual OpenWrt installation for the MF289F](guides/02-openwrt-installation.md)
- [Wi-Fi, LTE, and post-installation setup](guides/03-wifi-lte-and-post-install.md)
- [Flasher commands and development](flasher/README.md)

Provided for educational use and for owners maintaining or migrating their own ZTE hardware.
