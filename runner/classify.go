package main

import (
	"fmt"
	"time"
)

// The probe has no way to send data back to the PC, so the runner reads the
// outcome from how long the phone stays away before it reappears in fastboot.
// These durations mirror the delays in shim/shim.c (LOADER_MS, BANDS_MS,
// HOLD_MS, RESET_OK_S, RESET_PANIC_S). Change them in both places.
const (
	probeLoader     = 1500 * time.Millisecond // "looking for an xnu payload"
	probeBands      = 4 * time.Second         // colour bands
	probeHold       = 30 * time.Second        // screens 1 and 2
	probeSMP        = 500 * time.Millisecond  // waiting for the cores to report
	probeTests      = 700 * time.Millisecond  // MMU and interrupt tests
	probeResetOK    = 70 * time.Second        // screen 3 after a clean run
	probeResetPanic = 40 * time.Second        // blue panic screen
)

// Verdict is what the timing says happened.
type Verdict int

const (
	VerdictCompleted  Verdict = iota // ran all three screens and reset itself
	VerdictCrashFacts                // blue screen while gathering boot facts (screen 1)
	VerdictCrashCores                // blue screen while starting the cores (screen 2)
	VerdictCrashTests                // blue screen in the MMU / interrupt tests (screen 3)
	VerdictImmediate                 // back almost at once: the image never really ran
	VerdictUnclear                   // came back, but at a time no outcome explains
)

type outcome struct {
	verdict Verdict
	// when the shim itself would reset, counted from its first instruction,
	// ignoring the time it spends drawing
	at time.Duration
}

func probeOutcomes() []outcome {
	facts := probeLoader + probeBands
	cores := facts + probeHold
	tests := cores + probeSMP + probeHold
	done := tests + probeTests
	return []outcome{
		{VerdictCrashFacts, facts + probeResetPanic},
		{VerdictCrashCores, cores + probeResetPanic},
		{VerdictCrashTests, tests + probeResetPanic},
		{VerdictCompleted, done + probeResetOK},
	}
}

const (
	// Drawing with the MMU off, loading the image, USB enumeration jitter.
	slackEarly = 8 * time.Second  // the phone may come back this much sooner than computed
	slackLate  = 14 * time.Second // ... or this much later
	immediate  = 12 * time.Second // back this fast: the image never got going
)

// Classify turns "seconds away from fastboot" into a verdict. away is measured
// from the moment `fastboot boot` reports success until the phone is listed by
// `fastboot devices` again; baseline is how long the same phone needs for a
// plain `fastboot reboot bootloader`, which is subtracted first.
func Classify(away, baseline time.Duration) (Verdict, time.Duration) {
	ran := away - baseline
	if ran < immediate {
		return VerdictImmediate, ran
	}
	for _, o := range probeOutcomes() {
		if ran >= o.at-slackEarly && ran <= o.at+slackLate {
			return o.verdict, ran
		}
	}
	return VerdictUnclear, ran
}

func (v Verdict) String() string {
	switch v {
	case VerdictCompleted:
		return "COMPLETED"
	case VerdictCrashFacts:
		return "CRASHED on screen 1 (boot facts)"
	case VerdictCrashCores:
		return "CRASHED on screen 2 (cores)"
	case VerdictCrashTests:
		return "CRASHED on screen 3 (MMU, interrupts)"
	case VerdictImmediate:
		return "DID NOT RUN (back in fastboot almost at once)"
	default:
		return "UNCLEAR"
	}
}

// Explain says what the verdict means and what to do next.
func (v Verdict) Explain() string {
	switch v {
	case VerdictCompleted:
		return "The probe ran all three screens and reset the phone itself. " +
			"If the screen showed the text, photograph or film it on the next run: " +
			"the numbers on it are the input for the kernel stage. " +
			"If the screen stayed dark or showed garbage, the framebuffer address or format is wrong."
	case VerdictCrashFacts, VerdictCrashCores, VerdictCrashTests:
		return "The timing matches the probe's blue panic screen, which stays up for " +
			fmt.Sprint(int(probeResetPanic.Seconds())) + " seconds. " +
			"Run it again and photograph the blue screen: it names the stage and the faulting address."
	case VerdictImmediate:
		return "The bootloader accepted the image but the phone was back in fastboot right away, " +
			"so the image was not started or reset before its first screen. " +
			"The likely cause is the boot image format; the fallback is a header v2 image with the stock device tree."
	default:
		return "The phone came back at a time that matches neither a clean run nor a panic screen. " +
			"A watchdog reset or a bootloader timeout would look like this. Send the report."
	}
}

// Exit codes of the program.
const (
	exitOK         = 0
	exitUsage      = 1
	exitNoPhone    = 2
	exitLocked     = 3
	exitWrongPhone = 4
	exitRejected   = 5
	exitCrashed    = 6
	exitHung       = 7
	exitUnclear    = 8
)

func (v Verdict) exitCode() int {
	switch v {
	case VerdictCompleted:
		return exitOK
	case VerdictCrashFacts, VerdictCrashCores, VerdictCrashTests:
		return exitCrashed
	case VerdictImmediate:
		return exitRejected
	default:
		return exitUnclear
	}
}
