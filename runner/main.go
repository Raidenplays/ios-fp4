// fp4run boots the Fairphone 4 probe image (or any other boot image) on a
// phone in RAM, waits for the phone to come back, and reports what happened.
// It needs no keyboard input, so it can run unattended.
//
// It drives Google's adb and fastboot programs and only sends the commands
// listed at RunFlow in flow.go. Nothing is ever written to the phone's storage.
package main

import (
	"crypto/sha256"
	_ "embed"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const version = "0.1"

// The probe image this program was built with (runner/build.sh copies it in).
//
//go:embed fp4-probe.img
var probeImage []byte

func main() {
	code := realMain()
	pauseIfOwnConsole()
	os.Exit(code)
}

func realMain() int {
	var (
		image      = flag.String("image", "", "boot this image instead of the built-in probe")
		toolsDir   = flag.String("tools", "", "folder that holds adb and fastboot (default: next to this program, platform-tools, then PATH)")
		serial     = flag.String("serial", "", "serial number of the phone, if several are plugged in")
		wait       = flag.Duration("wait", 10*time.Minute, "how long to wait for a phone to be plugged in")
		timeout    = flag.Duration("timeout", 6*time.Minute, "how long the image may run before it counts as hung")
		reboot     = flag.Bool("reboot", false, "start Android again afterwards (default: leave the phone in fastboot)")
		anyProduct = flag.Bool("any-product", false, "do not insist on a Fairphone 4")
		reportPath = flag.String("report", "fp4run-report.txt", "where to write the report")
		extract    = flag.String("extract", "", "write the built-in probe image to this file and exit")
		showVer    = flag.Bool("version", false, "print the version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "fp4run %s: boot the Fairphone 4 probe image in RAM and report the outcome.\n\n"+
			"Plug in the phone (fastboot mode, or Android with USB debugging on) and run it.\n"+
			"Nothing is written to the phone. The bootloader has to be unlocked already.\n\nOptions:\n", version)
		flag.PrintDefaults()
	}
	flag.Parse()

	sum := sha256.Sum256(probeImage)
	if *showVer {
		fmt.Printf("fp4run %s (%s/%s), built-in probe image sha256 %x\n", version, runtime.GOOS, runtime.GOARCH, sum)
		return exitOK
	}
	if *extract != "" {
		if err := os.WriteFile(*extract, probeImage, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return exitUsage
		}
		fmt.Printf("wrote %s (%d bytes)\n", *extract, len(probeImage))
		return exitOK
	}

	start := time.Now()
	var log []string
	logf := func(format string, args ...any) {
		line := fmt.Sprintf("[%6.1fs] ", time.Since(start).Seconds()) + fmt.Sprintf(format, args...)
		log = append(log, line)
		fmt.Println(line)
	}

	fmt.Printf("fp4run %s\n\n", version)
	tools, err := newRealTools(*toolsDir)
	if err != nil {
		fmt.Println("fastboot was not found.")
		fmt.Println("Download \"SDK Platform-Tools\" from https://developer.android.com/tools/releases/platform-tools,")
		fmt.Println("unzip it, and put the platform-tools folder next to this program (or pass -tools FOLDER).")
		return exitUsage
	}
	logf("fastboot: %s", tools.fastboot)
	if tools.HasADB() {
		logf("adb:      %s", tools.adb)
	} else {
		logf("adb:      not found (fine if the phone is already in fastboot)")
	}

	cfg := Config{
		Serial: *serial, WaitPhone: *wait, BootTimeout: *timeout,
		RebootAfter: *reboot, AnyProduct: *anyProduct,
	}
	imageDesc := ""
	if *image != "" {
		data, err := os.ReadFile(*image)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return exitUsage
		}
		if len(data) < 8 || string(data[:8]) != "ANDROID!" {
			fmt.Fprintf(os.Stderr, "error: %s is not an Android boot image\n", *image)
			return exitUsage
		}
		cfg.ImagePath = *image
		imgSum := sha256.Sum256(data)
		// the probe passed by file is still the probe
		cfg.IsProbe = imgSum == sum
		imageDesc = fmt.Sprintf("%s, %d bytes, sha256 %x", *image, len(data), imgSum)
	} else {
		tmp, err := os.CreateTemp("", "fp4-probe-*.img")
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return exitUsage
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.Write(probeImage); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return exitUsage
		}
		tmp.Close()
		cfg.ImagePath = tmp.Name()
		cfg.IsProbe = true
		imageDesc = fmt.Sprintf("built-in probe, %d bytes, sha256 %x", len(probeImage), sum)
	}
	logf("image:    %s", imageDesc)

	res := RunFlow(cfg, tools, realClock{}, logf)

	fmt.Println()
	fmt.Println("==== RESULT ====")
	fmt.Println(res.Summary)
	if res.Advice != "" {
		fmt.Println()
		fmt.Println(wrap(res.Advice, 78))
	}

	report := buildReport(start, imageDesc, tools, res, log)
	if err := os.WriteFile(*reportPath, []byte(report), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "\ncould not write the report:", err)
	} else {
		abs, _ := filepath.Abs(*reportPath)
		fmt.Printf("\nReport saved to %s\n", abs)
	}
	return res.ExitCode
}

func buildReport(start time.Time, imageDesc string, tools *realTools, res Result, log []string) string {
	var b strings.Builder
	nl := "\n"
	if runtime.GOOS == "windows" {
		nl = "\r\n" // so Notepad shows it properly
	}
	w := func(format string, args ...any) { b.WriteString(fmt.Sprintf(format, args...) + nl) }

	w("fp4run %s report, %s", version, start.Format("2006-01-02 15:04:05 -0700"))
	w("host: %s/%s", runtime.GOOS, runtime.GOARCH)
	w("image: %s", imageDesc)
	if out, err := tools.Run("fastboot", cmdTimeout, "--version"); err == nil {
		w("fastboot: %s", firstLine(out))
	}
	w("")
	w("RESULT: %s", res.Summary)
	w("exit code: %d", res.ExitCode)
	if res.Advice != "" {
		w("")
		for _, line := range strings.Split(wrap(res.Advice, 78), "\n") {
			w("%s", line)
		}
	}
	w("")
	w("phone: product %q, unlocked %q, serial %s", res.Product, res.Unlocked, mask(res.Serial))
	w("bootloader restart: %s", secs(res.Baseline))
	if res.Away > 0 {
		w("away after fastboot boot: %.1f s (minus restart: %.1f s)", res.Away.Seconds(), res.Ran.Seconds())
	}
	if res.Classified {
		w("expected times for the probe itself, before the phone's restart time is added:")
		for _, o := range probeOutcomes() {
			w("  %6.1f s  %s", o.at.Seconds(), o.verdict)
		}
	}
	w("")
	w("---- log ----")
	for _, line := range log {
		w("%s", line)
	}
	if res.BootOutput != "" {
		w("")
		w("---- fastboot boot ----")
		for _, line := range strings.Split(res.BootOutput, "\n") {
			w("%s", strings.TrimRight(line, "\r"))
		}
	}
	if res.GetvarAll != "" {
		w("")
		w("---- fastboot getvar all (serial masked) ----")
		for _, line := range strings.Split(strings.TrimSpace(res.GetvarAll), "\n") {
			w("%s", strings.TrimRight(line, "\r"))
		}
	}
	return b.String()
}

// wrap breaks text into lines of at most width characters.
func wrap(text string, width int) string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && len(line)+1+len(word) > width {
			lines = append(lines, line)
			line = word
		} else if line == "" {
			line = word
		} else {
			line += " " + word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
