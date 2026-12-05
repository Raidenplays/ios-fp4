package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeClock only moves when something sleeps or a command "runs".
type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time        { return c.t }
func (c *fakeClock) Sleep(d time.Duration) { c.t = c.t.Add(d) }

// fakePhone answers adb and fastboot the way a Fairphone 4 does, on the fake clock.
type fakePhone struct {
	clock    *fakeClock
	serial   string
	product  string
	unlocked string
	hasADB   bool

	mode      string    // "fastboot", "android", "unauthorized", "away", "gone"
	backAt    time.Time // when "away" ends
	backAs    string    // what it comes back as
	restart   time.Duration
	bootRuns  time.Duration // how long the booted image keeps the phone away (0 = forever)
	bootAs    string        // what the phone is after the image: "fastboot" or "android"
	bootFails string        // fastboot boot prints this and fails
	bootStays bool          // fastboot boot says OKAY but the phone stays in fastboot
	sent      []string      // every command that would have changed the phone's state
}

func newFakePhone() *fakePhone {
	return &fakePhone{
		clock: &fakeClock{t: time.Unix(1_800_000_000, 0)}, serial: "4b41f00d", product: "FP4", unlocked: "yes",
		hasADB: true, mode: "fastboot", restart: 9 * time.Second, bootAs: "fastboot",
	}
}

func (p *fakePhone) HasADB() bool { return p.hasADB }

func (p *fakePhone) tick() {
	p.clock.Sleep(80 * time.Millisecond) // every command takes a moment
	if p.mode == "away" && !p.clock.Now().Before(p.backAt) {
		p.mode = p.backAs
	}
}

func (p *fakePhone) goAway(d time.Duration, as string) {
	p.mode, p.backAt, p.backAs = "away", p.clock.Now().Add(d), as
	if d == 0 {
		p.mode = "gone"
	}
}

func (p *fakePhone) Run(tool string, _ time.Duration, args ...string) (string, error) {
	p.tick()
	cmd := tool + " " + strings.Join(args, " ")
	if len(args) >= 2 && args[0] == "-s" {
		if args[1] != p.serial {
			return "", errors.New("no such device")
		}
		args = args[2:]
	}
	sub := strings.Join(args, " ")
	if tool == "adb" {
		switch {
		case sub == "devices":
			out := "List of devices attached\n"
			if p.mode == "android" {
				out += p.serial + "\tdevice\n"
			} else if p.mode == "unauthorized" {
				out += p.serial + "\tunauthorized\n"
			}
			return out, nil
		case sub == "reboot bootloader" && p.mode == "android":
			p.sent = append(p.sent, cmd)
			p.goAway(p.restart, "fastboot")
			return "", nil
		}
		return "", errors.New("adb: device not found")
	}
	if sub == "devices" {
		if p.mode == "fastboot" {
			return p.serial + "\t fastboot\n", nil
		}
		return "", nil
	}
	if sub == "--version" {
		return "fastboot version 36.0.0-13206524\n", nil
	}
	if p.mode != "fastboot" {
		return "< waiting for any device >\n", errors.New("timeout")
	}
	switch {
	case sub == "getvar product":
		return "product: " + p.product + "\nFinished. Total time: 0.001s\n", nil
	case sub == "getvar unlocked":
		return "unlocked: " + p.unlocked + "\nFinished. Total time: 0.001s\n", nil
	case sub == "getvar all":
		return "(bootloader) serialno:" + p.serial + "\n(bootloader) product:" + p.product + "\nall: \nFinished.\n", nil
	case sub == "reboot bootloader":
		p.sent = append(p.sent, cmd)
		p.goAway(p.restart, "fastboot")
		return "Rebooting into bootloader                          OKAY [  0.000s]\nFinished.\n", nil
	case sub == "reboot":
		p.sent = append(p.sent, cmd)
		p.goAway(40*time.Second, "android")
		return "Rebooting                                          OKAY [  0.000s]\n", nil
	case strings.HasPrefix(sub, "boot "):
		p.sent = append(p.sent, "fastboot boot")
		if p.bootFails != "" {
			return "Sending 'boot.img' (264 KB)                        OKAY [  0.012s]\nBooting                                            FAILED (remote: '" + p.bootFails + "')\nfastboot: error: Command failed\n", errors.New("exit status 1")
		}
		if !p.bootStays {
			// ~1 s to start the image, then its own run time, then the bootloader restart
			if p.bootRuns == 0 {
				p.goAway(0, "")
			} else {
				p.goAway(time.Second+p.bootRuns+p.restart-time.Second, p.bootAs)
			}
		}
		return "Sending 'boot.img' (264 KB)                        OKAY [  0.012s]\nBooting                                            OKAY [  0.105s]\nFinished. Total time: 0.160s\n", nil
	}
	return "", fmt.Errorf("fake phone: unexpected command %q", cmd)
}

func runFake(t *testing.T, p *fakePhone, cfg Config) (Result, []string) {
	t.Helper()
	if cfg.WaitPhone == 0 {
		cfg.WaitPhone = 2 * time.Minute
	}
	if cfg.BootTimeout == 0 {
		cfg.BootTimeout = 6 * time.Minute
	}
	cfg.ImagePath, cfg.IsProbe = "probe.img", true
	var log []string
	res := RunFlow(cfg, p, p.clock, func(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) })
	return res, log
}

// How long the real probe runs before it resets, per shim/shim.c, plus a few
// seconds of drawing that the delays do not account for.
const draw = 3 * time.Second

func TestProbeOutcomes(t *testing.T) {
	cases := []struct {
		name string
		runs time.Duration
		want Verdict
		code int
	}{
		{"clean run", 136700*time.Millisecond + draw, VerdictCompleted, exitOK},
		{"panic on screen 1", 45500*time.Millisecond + draw, VerdictCrashFacts, exitCrashed},
		{"panic at the very start", 40 * time.Second, VerdictCrashFacts, exitCrashed},
		{"panic on screen 2", 75500*time.Millisecond + draw, VerdictCrashCores, exitCrashed},
		{"panic on screen 3", 106*time.Second + draw, VerdictCrashTests, exitCrashed},
		{"reset after 3 s", 3 * time.Second, VerdictImmediate, exitRejected},
		{"reset at 20 s, before any outcome", 20 * time.Second, VerdictUnclear, exitUnclear},
		{"came back at an odd time", 200 * time.Second, VerdictUnclear, exitUnclear},
	}
	for _, c := range cases {
		for _, restart := range []time.Duration{4 * time.Second, 9 * time.Second, 18 * time.Second} {
			p := newFakePhone()
			p.bootRuns, p.restart = c.runs, restart
			res, log := runFake(t, p, Config{})
			if res.Verdict != c.want || res.ExitCode != c.code || !res.Returned {
				t.Errorf("%s (restart %s): verdict %v exit %d returned %v, want %v exit %d\n%s",
					c.name, restart, res.Verdict, res.ExitCode, res.Returned, c.want, c.code, strings.Join(log, "\n"))
			}
			if d := res.Baseline - restart; d < -time.Second || d > time.Second {
				t.Errorf("%s: measured baseline %s, phone restarts in %s", c.name, res.Baseline, restart)
			}
		}
	}
}

func TestOnlyHarmlessCommands(t *testing.T) {
	p := newFakePhone()
	p.mode = "android"
	p.bootRuns = 140 * time.Second
	res, _ := runFake(t, p, Config{RebootAfter: true})
	if res.ExitCode != exitOK {
		t.Fatalf("exit %d: %s", res.ExitCode, res.Summary)
	}
	want := "adb -s 4b41f00d reboot bootloader|fastboot -s 4b41f00d reboot bootloader|fastboot boot|fastboot -s 4b41f00d reboot"
	if got := strings.Join(p.sent, "|"); got != want {
		t.Errorf("commands sent:\n got %s\nwant %s", got, want)
	}
}

func TestLockedBootloaderSendsNothing(t *testing.T) {
	p := newFakePhone()
	p.unlocked = "no"
	res, _ := runFake(t, p, Config{})
	if res.ExitCode != exitLocked || len(p.sent) != 0 {
		t.Errorf("exit %d, sent %v", res.ExitCode, p.sent)
	}
}

func TestWrongPhoneSendsNothing(t *testing.T) {
	p := newFakePhone()
	p.product = "sweet"
	res, _ := runFake(t, p, Config{})
	if res.ExitCode != exitWrongPhone || len(p.sent) != 0 {
		t.Errorf("exit %d, sent %v", res.ExitCode, p.sent)
	}
	p = newFakePhone()
	p.product = "sweet"
	p.bootRuns = 140 * time.Second
	if res, _ := runFake(t, p, Config{AnyProduct: true}); res.ExitCode != exitOK {
		t.Errorf("-any-product: exit %d", res.ExitCode)
	}
}

func TestBootloaderRefusesImage(t *testing.T) {
	p := newFakePhone()
	p.bootFails = "Failed to load/authenticate boot image: Load Error"
	res, _ := runFake(t, p, Config{})
	if res.ExitCode != exitRejected || !strings.Contains(res.BootOutput, "Load Error") {
		t.Errorf("exit %d, output %q", res.ExitCode, res.BootOutput)
	}
}

func TestPhoneNeverLeavesFastboot(t *testing.T) {
	p := newFakePhone()
	p.bootStays = true
	res, _ := runFake(t, p, Config{})
	if res.ExitCode != exitRejected || res.Verdict != VerdictImmediate {
		t.Errorf("exit %d verdict %v", res.ExitCode, res.Verdict)
	}
}

func TestHang(t *testing.T) {
	p := newFakePhone()
	p.bootRuns = 0 // never comes back
	res, _ := runFake(t, p, Config{BootTimeout: 4 * time.Minute})
	if res.ExitCode != exitHung || res.Returned {
		t.Errorf("exit %d returned %v", res.ExitCode, res.Returned)
	}
}

func TestComesBackAsAndroid(t *testing.T) {
	p := newFakePhone()
	p.bootRuns, p.bootAs = 30*time.Second, "android"
	res, _ := runFake(t, p, Config{})
	if res.ExitCode != exitUnclear || !res.InAndroid {
		t.Errorf("exit %d inAndroid %v: %s", res.ExitCode, res.InAndroid, res.Summary)
	}
}

func TestNoPhone(t *testing.T) {
	p := newFakePhone()
	p.mode = "gone"
	res, _ := runFake(t, p, Config{WaitPhone: 30 * time.Second})
	if res.ExitCode != exitNoPhone {
		t.Errorf("exit %d", res.ExitCode)
	}
}

func TestUnauthorizedThenManualFastboot(t *testing.T) {
	p := newFakePhone()
	p.mode = "unauthorized"
	p.bootRuns = 140 * time.Second
	// the user gives up on the prompt and enters fastboot by hand after 20 s
	p.goAway(20*time.Second, "fastboot")
	p.mode, p.backAs = "away", "fastboot"
	res, _ := runFake(t, p, Config{})
	if res.ExitCode != exitOK {
		t.Errorf("exit %d: %s", res.ExitCode, res.Summary)
	}
}

func TestWithoutADB(t *testing.T) {
	p := newFakePhone()
	p.hasADB = false
	p.bootRuns = 140 * time.Second
	if res, _ := runFake(t, p, Config{}); res.ExitCode != exitOK {
		t.Errorf("exit %d: %s", res.ExitCode, res.Summary)
	}
}

func TestSerialIsMasked(t *testing.T) {
	p := newFakePhone()
	p.bootRuns = 140 * time.Second
	res, log := runFake(t, p, Config{})
	if strings.Contains(res.GetvarAll, p.serial) || strings.Contains(strings.Join(log, "\n"), p.serial) {
		t.Errorf("serial leaked into the report or log")
	}
}

func TestOutcomeWindowsDoNotOverlap(t *testing.T) {
	prev := immediate
	for _, o := range probeOutcomes() {
		lo, hi := o.at-slackEarly, o.at+slackLate
		if lo <= prev {
			t.Errorf("%v: window starts at %s, previous ends at %s", o.verdict, lo, prev)
		}
		prev = hi
	}
}
