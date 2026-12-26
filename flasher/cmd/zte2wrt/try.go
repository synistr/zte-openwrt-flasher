package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/synistr/zte-openwrt-flasher/flasher/internal/backup"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/device"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/fit"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/stage1"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/transport"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/trystart"
	"github.com/synistr/zte-openwrt-flasher/flasher/internal/webui"
)

// cmdTry starts a test image once on the MF297D. The stock firmware stays
// installed and comes back with the next start.
func cmdTry(args []string, stdout, stderr io.Writer) int {
	lang := detectSystemLang()
	fs := flag.NewFlagSet("try", flag.ContinueOnError)
	fs.SetOutput(stderr)
	o := addStockCLIFlags(fs)
	mode := fs.String("mode", "preflight", "preflight (writes nothing), execute, hardware or remove")
	imagePath := fs.String("image", "", "OpenWrt initramfs-uImage.itb for the MF297D")
	backupDir := fs.String("backup-dir", "./backup-mtd00-mtd19", "Verified full backup directory")
	confirm := fs.Bool("confirm", false, "Confirm the one-time start when --mode=execute")
	reportPath := fs.String("report", "mf297d-test.md", "File for the test report")
	sshHost := fs.String("ssh-host", "192.168.1.1", "OpenWrt SSH host")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	needsImage := *mode == "preflight" || *mode == "execute"
	if fs.NArg() != 0 || needsImage != (*imagePath != "") || (!needsImage && *mode != "hardware" && *mode != "remove") {
		fmt.Fprintln(stderr, trLang(lang,
			"Verwendung: zte2wrt try --image openwrt-...-zte_mf297d-initramfs-uImage.itb [--mode preflight|execute] [--confirm] [--backup-dir dir] [Live-Optionen]\n            zte2wrt try --mode hardware|remove [--backup-dir dir]",
			"Usage: zte2wrt try --image openwrt-...-zte_mf297d-initramfs-uImage.itb [--mode preflight|execute] [--confirm] [--backup-dir dir] [live options]\n       zte2wrt try --mode hardware|remove [--backup-dir dir]"))
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "%s: %v\n", trLang(lang, "FEHLER", "ERROR"), err)
		printNoCallbackHint(stderr, lang, err)
		return 1
	}
	if *mode == "execute" && !*confirm {
		return fail(fmt.Errorf("%s", trLang(lang, "--mode=execute benötigt zusätzlich --confirm", "--mode=execute also requires --confirm")))
	}
	log := func(line string) { fmt.Fprintf(stderr, "[try] %s\n", line) }
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := o.client()
	if *mode == "remove" {
		if _, err := o.probeStockTarget(ctx, lang, client, stderr); err != nil {
			return fail(err)
		}
		if err := trystart.Remove(ctx, client); err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, trLang(lang, "Das temporäre OpenWrt ist gelöscht.", "The temporary OpenWrt is deleted."))
		return 0
	}

	saved, err := backup.VerifyExistingBackupDirForProfile(*backupDir, device.MF297D)
	if err != nil {
		return fail(fmt.Errorf(trLang(lang, "verifiziertes Vollbackup erforderlich: %w", "verified full backup required: %w"), err))
	}
	openwrt := transport.NewSSHRunner(transport.SSHConfig{
		Host: *sshHost, Port: 22, User: "root", ConnectTimeout: 10 * time.Second, CommandTimeout: 5 * time.Minute,
	})
	if *mode == "hardware" {
		return tryHardware(ctx, lang, openwrt, *backupDir, saved, *reportPath, stdout, stderr)
	}

	image, err := fit.VerifyInitramfs(*imagePath, false)
	if err != nil {
		return fail(err)
	}
	probe, err := o.probeStockTarget(ctx, lang, client, stderr)
	if err != nil {
		return fail(err)
	}
	if err := device.CheckStockModel(image.DeviceID, probe.DeviceID, probe.Firmware); err != nil {
		return fail(err)
	}
	log(trLang(lang, "Router und Bootloader werden geprüft, das dauert etwa eine Minute...", "Checking the router and its bootloader, this takes about a minute..."))
	start, err := trystart.Prepare(ctx, client, *backupDir, saved, image)
	if err != nil {
		return fail(err)
	}
	if *mode == "preflight" {
		fmt.Fprintln(stdout, trLang(lang,
			"TRY_PREFLIGHT_OK. Nichts wurde geschrieben. Starten mit: --mode execute --confirm",
			"TRY_PREFLIGHT_OK. Nothing was written. To start it: --mode execute --confirm"))
		return 0
	}
	head := fmt.Sprintf("# ZTE MF297D test\n\n- ZTE2WRT %s\n- Stock firmware: %s\n- Image SHA-256: %s\n\n## Stock network addresses\n\n```text\n%s\n```\n",
		webui.AppVersion, probe.Firmware, image.SHA256, start.StockAddresses)
	if err := os.WriteFile(*reportPath, []byte(head), 0600); err != nil {
		return fail(err)
	}
	if err := start.Write(ctx, log); err != nil {
		return fail(err)
	}
	log(trLang(lang, "Der Router startet neu...", "Restarting the router..."))
	if err := stage1.TriggerReboot(ctx, client); err != nil {
		// The answer can get lost, the router is on its way then.
		log(err.Error())
	}
	log(trLang(lang,
		"Warte auf OpenWrt unter "+*sshHost+". Der Computer muss per Kabel verbunden sein, WLAN ist dort aus.",
		"Waiting for OpenWrt at "+*sshHost+". This computer needs a cable to the router, Wi-Fi is off there."))
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := trystart.Wait(waitCtx, openwrt); err != nil {
		fmt.Fprintln(stderr, trLang(lang,
			"OpenWrt antwortet nicht. Ist unter "+o.routerIP+" wieder die normale Router-Seite da, hat der Bootloader OpenWrt übersprungen. Das ist harmlos.\nSonst prüfe das Kabel oder nimm einen anderen Anschluss am Router und führe dann aus: zte2wrt try --mode hardware\nBleibt es dabei, zieh den Stecker des Routers und steck ihn wieder ein. Dann startet wieder die Original-Firmware.",
			"OpenWrt doesn't answer. If the normal router page is back at "+o.routerIP+", the bootloader skipped OpenWrt. That is harmless.\nOtherwise check the cable or use another port on the router, then run: zte2wrt try --mode hardware\nIf that doesn't help, unplug the router and plug it in again. The stock firmware then starts again."))
		return 1
	}
	return tryHardware(ctx, lang, openwrt, *backupDir, saved, *reportPath, stdout, stderr)
}

func tryHardware(ctx context.Context, lang string, openwrt trystart.Router, dir string, saved *backup.Manifest, reportPath string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, trLang(lang, "[try] OpenWrt läuft, Hardware wird geprüft...", "[try] OpenWrt is running, checking the hardware..."))
	hw, err := trystart.CheckHardware(ctx, openwrt, dir, saved)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", trLang(lang, "FEHLER", "ERROR"), err)
		return 1
	}
	result := "Everything answered."
	if len(hw.Problems) > 0 {
		result = "- " + strings.Join(hw.Problems, "\n- ")
	}
	f, err := os.OpenFile(reportPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err == nil {
		_, err = fmt.Fprintf(f, "\n## OpenWrt\n\n%s\n\n```text\n%s\n```\n\n<details><summary>Kernel log</summary>\n\n```text\n%s\n```\n\n</details>\n",
			result, strings.TrimSpace(hw.Text), strings.TrimSpace(hw.Log))
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", trLang(lang, "FEHLER", "ERROR"), err)
		return 1
	}
	if abs, err := filepath.Abs(reportPath); err == nil {
		reportPath = abs
	}
	fmt.Fprintf(stdout, "%s\n\n%s\n\n", strings.TrimSpace(hw.Text), result)
	fmt.Fprintf(stdout, trLang(lang,
		"Bericht: %s (ohne Seriennummern, IMEI und Adressen)\n",
		"Report: %s (without serial numbers, IMEI and addresses)\n"), reportPath)
	if !hw.Installed {
		fmt.Fprintln(stdout, trLang(lang,
			"OpenWrt läuft nur im Arbeitsspeicher. Wenn du den Router kurz vom Strom trennst, startet wieder die Original-Firmware.",
			"OpenWrt only runs from memory. If you unplug the router briefly, the stock firmware starts again."))
	}
	return 0
}
