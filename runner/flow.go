package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Tools runs adb and fastboot. The real one starts processes (exec.go); the
// tests use a simulated phone.
type Tools interface {
	// Run returns the tool's combined stdout and stderr. fastboot reports
	// almost everything on stderr.
	Run(tool string, timeout time.Duration, args ...string) (string, error)
	HasADB() bool
}

// Clock lets the tests run the whole procedure without waiting.
type Clock interface {
	Now() time.Time
	Sleep(time.Duration)
}

type Config struct {
	Serial      string        // only talk to this phone ("" = the one that is plugged in)
	ImagePath   string        // boot image to load into RAM
	IsProbe     bool          // ImagePath is the probe: time it and classify the outcome
	WaitPhone   time.Duration // how long to wait for a phone to show up
	BootTimeout time.Duration // how long the image may run before we call it hung
	RebootAfter bool          // start Android again when done
	AnyProduct  bool          // do not insist on a Fairphone 4
}

type Result struct {
	Serial     string
	Product    string
	Unlocked   string
	GetvarAll  string
	BootOutput string
	Baseline   time.Duration // plain "reboot bootloader" round trip
	Away       time.Duration // boot command OK -> back in fastboot
	Ran        time.Duration // Away - Baseline
	Returned   bool          // the phone came back to fastboot
	InAndroid  bool          // ... or it came back as an adb device instead
	Verdict    Verdict
	Classified bool
	ExitCode   int
	Summary    string
	Advice     string
}

type flow struct {
	cfg   Config
	tools Tools
	clock Clock
	logf  func(format string, args ...any)
	res   Result
}

const (
	cmdTimeout      = 20 * time.Second
	bootCmdTimeout  = 2 * time.Minute
	pollEvery       = 500 * time.Millisecond
	goneTimeout     = 20 * time.Second // the phone must leave fastboot this soon after a reboot/boot command
	baselineTimeout = 2 * time.Minute
	defaultBaseline = 8 * time.Second
)

// RunFlow does the whole job. It only ever sends these commands to the phone:
//
//	adb reboot bootloader
//	fastboot getvar ...            (read-only)
//	fastboot reboot bootloader     (restart, to time it)
//	fastboot boot IMAGE            (load into RAM; nothing is written to storage)
//	fastboot reboot                (only with --reboot)
//
// It never unlocks, flashes, erases or formats anything.
func RunFlow(cfg Config, tools Tools, clock Clock, logf func(string, ...any)) Result {
	f := &flow{cfg: cfg, tools: tools, clock: clock, logf: logf}
	f.run()
	return f.res
}

func (f *flow) finish(code int, summary, advice string) {
	f.res.ExitCode, f.res.Summary, f.res.Advice = code, summary, advice
}

func (f *flow) run() {
	serial, ok := f.findPhone()
	if !ok {
		return
	}
	f.res.Serial = serial

	f.res.Product = f.getvar(serial, "product")
	f.logf("phone: product %q, serial %s", f.res.Product, mask(serial))
	if !f.cfg.AnyProduct && !strings.Contains(strings.ToUpper(f.res.Product), "FP4") {
		f.finish(exitWrongPhone, fmt.Sprintf("This is not a Fairphone 4 (the bootloader says product %q).", f.res.Product),
			"The image is built for the Fairphone 4's memory layout. Nothing was sent to the phone. If this is a Fairphone 4 after all, run again with -any-product.")
		return
	}

	f.res.Unlocked = f.getvar(serial, "unlocked")
	if f.res.Unlocked != "yes" {
		f.finish(exitLocked, fmt.Sprintf("The bootloader is locked (unlocked: %q).", f.res.Unlocked),
			"A locked bootloader refuses `fastboot boot`. Unlocking cannot be automated: it needs the code from "+
				"Fairphone's website, the OEM unlocking switch in Developer options, and a confirmation on the phone's "+
				"own screen, and it wipes the phone. Nothing was sent to the phone.")
		return
	}
	f.logf("bootloader is unlocked")

	if out, err := f.tools.Run("fastboot", cmdTimeout, "-s", serial, "getvar", "all"); err == nil || out != "" {
		f.res.GetvarAll = strings.ReplaceAll(out, serial, mask(serial))
	}

	f.res.Baseline = defaultBaseline
	if f.cfg.IsProbe {
		if !f.measureBaseline(serial) {
			return
		}
	}

	f.logf("loading %s into RAM (fastboot boot)", f.cfg.ImagePath)
	out, err := f.tools.Run("fastboot", bootCmdTimeout, "-s", serial, "boot", f.cfg.ImagePath)
	f.res.BootOutput = strings.TrimSpace(out)
	for _, line := range strings.Split(f.res.BootOutput, "\n") {
		f.logf("  fastboot: %s", strings.TrimSpace(line))
	}
	if err != nil || strings.Contains(out, "FAILED") {
		f.finish(exitRejected, "The bootloader refused the image.",
			"The phone is still in fastboot and nothing was changed. Send the report: the line starting with FAILED says why.")
		return
	}
	started := f.clock.Now()

	if !f.waitGone(serial, goneTimeout) {
		f.res.Returned = true
		f.res.Verdict, f.res.Classified = VerdictImmediate, true
		f.finish(exitRejected, "fastboot said OKAY, but the phone never left fastboot.", VerdictImmediate.Explain())
		return
	}
	f.logf("the phone has left fastboot: the image is running")
	if f.cfg.IsProbe {
		f.logf("watch the screen: colour bands, then three text screens (30 s, 30 s, 70 s)")
	}

	back, android := f.waitBack(serial, started, f.cfg.BootTimeout)
	f.res.Away = f.clock.Now().Sub(started)
	f.res.Ran = f.res.Away - f.res.Baseline
	switch {
	case android:
		f.res.InAndroid = true
		f.res.Verdict, f.res.Classified = VerdictUnclear, true
		f.finish(exitUnclear, fmt.Sprintf("The phone restarted into Android after %s instead of returning to fastboot.", secs(f.res.Away)),
			"Something reset the phone that was not the probe (the probe always asks for fastboot). "+
				"A hardware watchdog would do this. Send the report.")
		return
	case !back:
		f.finish(exitHung, fmt.Sprintf("The phone did not come back within %s.", secs(f.cfg.BootTimeout)),
			"The image is hung or still running. Photograph the screen as it is, then hold Power for 10 to 15 seconds to restart the phone.")
		return
	}
	f.res.Returned = true
	f.logf("the phone is back in fastboot after %s", secs(f.res.Away))

	if f.cfg.IsProbe {
		f.res.Verdict, f.res.Ran = Classify(f.res.Away, f.res.Baseline)
		f.res.Classified = true
		f.finish(f.res.Verdict.exitCode(), fmt.Sprintf("%s. Away %s, of which about %s was the probe itself.",
			f.res.Verdict, secs(f.res.Away), secs(f.res.Ran)), f.res.Verdict.Explain())
	} else {
		f.finish(exitOK, fmt.Sprintf("The image ran and the phone returned to fastboot after %s.", secs(f.res.Away)), "")
	}

	if f.cfg.RebootAfter {
		f.logf("starting Android again (fastboot reboot)")
		f.tools.Run("fastboot", cmdTimeout, "-s", serial, "reboot")
	}
}

// findPhone waits until exactly one phone is in fastboot, sending it there
// through adb if it is running Android with USB debugging on.
func (f *flow) findPhone() (string, bool) {
	deadline := f.clock.Now().Add(f.cfg.WaitPhone)
	said := map[string]bool{}
	say := func(key, format string, args ...any) {
		if !said[key] {
			said[key] = true
			f.logf(format, args...)
		}
	}
	for {
		fb := f.filter(f.fastbootDevices())
		if len(fb) == 1 {
			return fb[0], true
		}
		if len(fb) > 1 {
			f.finish(exitUsage, fmt.Sprintf("%d phones are in fastboot.", len(fb)),
				"Unplug the others, or name one with --serial.")
			return "", false
		}
		if f.tools.HasADB() {
			for serial, state := range f.adbDevices() {
				if f.cfg.Serial != "" && serial != f.cfg.Serial {
					continue
				}
				switch state {
				case "device":
					if !said["reboot-"+serial] {
						said["reboot-"+serial] = true
						f.logf("phone %s is running Android: sending it to the bootloader", mask(serial))
						f.tools.Run("adb", cmdTimeout, "-s", serial, "reboot", "bootloader")
					}
				case "unauthorized":
					say("unauth", "the phone is asking \"Allow USB debugging?\": tap Allow, "+
						"or put it in fastboot yourself (power off, then hold Volume Down + Power)")
				}
			}
		}
		say("waiting", "waiting for the phone (up to %s): plug it in, in fastboot mode or in Android with USB debugging on", secs(f.cfg.WaitPhone))
		if !f.clock.Now().Before(deadline) {
			f.finish(exitNoPhone, "No phone showed up.",
				"If the phone is in fastboot and plugged in, Windows is missing the fastboot driver: open Device Manager, "+
					"find the entry with a warning sign (often called \"Android\"), and install Google's USB driver for it "+
					"as \"Android Bootloader Interface\". Also try another cable or port: some cables only charge.")
			return "", false
		}
		f.clock.Sleep(time.Second)
	}
}

// measureBaseline restarts the bootloader once and times the round trip, so
// the probe's own run time can be separated from the phone's restart time.
func (f *flow) measureBaseline(serial string) bool {
	f.logf("timing a plain bootloader restart first (fastboot reboot bootloader)")
	out, err := f.tools.Run("fastboot", cmdTimeout, "-s", serial, "reboot", "bootloader")
	if err != nil || strings.Contains(out, "FAILED") {
		f.logf("  could not restart the bootloader (%s): assuming %s", firstLine(out), secs(defaultBaseline))
		return true
	}
	start := f.clock.Now()
	if !f.waitGone(serial, goneTimeout) {
		f.logf("  the phone did not restart: assuming %s", secs(defaultBaseline))
		return true
	}
	back, _ := f.waitBack(serial, start, baselineTimeout)
	if !back {
		f.finish(exitHung, "The phone did not come back from a plain bootloader restart.",
			"Nothing was loaded onto it yet. Put it back in fastboot (power off, hold Volume Down + Power) and run this again.")
		return false
	}
	f.res.Baseline = f.clock.Now().Sub(start)
	f.logf("  bootloader restart takes %s on this phone", secs(f.res.Baseline))
	return true
}

func (f *flow) waitGone(serial string, timeout time.Duration) bool {
	deadline := f.clock.Now().Add(timeout)
	for {
		if !contains(f.fastbootDevices(), serial) {
			return true
		}
		if !f.clock.Now().Before(deadline) {
			return false
		}
		f.clock.Sleep(pollEvery)
	}
}

// waitBack polls until the phone is in fastboot again (back) or shows up as a
// running Android (android), or the timeout passes.
func (f *flow) waitBack(serial string, since time.Time, timeout time.Duration) (back, android bool) {
	deadline := since.Add(timeout)
	lastNote := since
	for n := 0; ; n++ {
		if contains(f.fastbootDevices(), serial) {
			return true, false
		}
		if f.tools.HasADB() && n%6 == 5 { // adb is slower to ask: every third second
			if state, ok := f.adbDevices()[serial]; ok && state != "offline" {
				return false, true
			}
		}
		now := f.clock.Now()
		if !now.Before(deadline) {
			return false, false
		}
		if now.Sub(lastNote) >= 30*time.Second {
			lastNote = now
			f.logf("  ... away for %s", secs(now.Sub(since)))
		}
		f.clock.Sleep(pollEvery)
	}
}

var (
	reFastbootDev = regexp.MustCompile(`(?m)^(\S+)\s+fastboot\b`)
	reADBDev      = regexp.MustCompile(`(?m)^(\S+)\t(device|unauthorized|offline|recovery|sideload)\b`)
)

func (f *flow) fastbootDevices() []string {
	out, _ := f.tools.Run("fastboot", cmdTimeout, "devices")
	var serials []string
	for _, m := range reFastbootDev.FindAllStringSubmatch(out, -1) {
		serials = append(serials, m[1])
	}
	return serials
}

func (f *flow) adbDevices() map[string]string {
	out, _ := f.tools.Run("adb", cmdTimeout, "devices")
	devs := map[string]string{}
	for _, m := range reADBDev.FindAllStringSubmatch(out, -1) {
		devs[m[1]] = m[2]
	}
	return devs
}

func (f *flow) filter(serials []string) []string {
	if f.cfg.Serial == "" {
		return serials
	}
	var out []string
	for _, s := range serials {
		if s == f.cfg.Serial {
			out = append(out, s)
		}
	}
	return out
}

// getvar reads one bootloader variable. fastboot prints "name: value".
func (f *flow) getvar(serial, name string) string {
	out, _ := f.tools.Run("fastboot", cmdTimeout, "-s", serial, "getvar", name)
	re := regexp.MustCompile(`(?mi)^(?:\(bootloader\)\s*)?` + regexp.QuoteMeta(name) + `:\s*(.*?)\s*$`)
	if m := re.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// mask hides most of a serial number in logs and in the report.
func mask(serial string) string {
	if len(serial) <= 3 {
		return "***"
	}
	return serial[:2] + strings.Repeat("*", len(serial)-3) + serial[len(serial)-1:]
}

func secs(d time.Duration) string {
	return fmt.Sprintf("%.0f s", d.Seconds())
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}
