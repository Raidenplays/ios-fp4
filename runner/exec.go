package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// realTools starts the adb and fastboot programs from Google's platform-tools.
type realTools struct {
	fastboot, adb string
}

func exeName(tool string) string {
	if runtime.GOOS == "windows" {
		return tool + ".exe"
	}
	return tool
}

// findTool looks in the folder given with --tools, next to this program, in a
// platform-tools folder next to it or in the current folder, then on PATH.
func findTool(tool, toolsDir string) string {
	name := exeName(tool)
	var dirs []string
	if toolsDir != "" {
		dirs = append(dirs, toolsDir)
	}
	if self, err := os.Executable(); err == nil {
		d := filepath.Dir(self)
		dirs = append(dirs, d, filepath.Join(d, "platform-tools"))
	}
	if cwd, err := os.Getwd(); err == nil {
		dirs = append(dirs, cwd, filepath.Join(cwd, "platform-tools"))
	}
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if toolsDir != "" {
		return "" // an explicit folder was given: do not fall back silently
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func newRealTools(toolsDir string) (*realTools, error) {
	t := &realTools{fastboot: findTool("fastboot", toolsDir), adb: findTool("adb", toolsDir)}
	if t.fastboot == "" {
		return nil, errors.New("fastboot was not found")
	}
	return t, nil
}

func (t *realTools) HasADB() bool { return t.adb != "" }

func (t *realTools) Run(tool string, timeout time.Duration, args ...string) (string, error) {
	path := t.fastboot
	if tool == "adb" {
		path = t.adb
	}
	if path == "" {
		return "", fmt.Errorf("%s is not available", tool)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = 2 * time.Second // do not hang on a child that keeps the pipe open (adb's server)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("%s %v: no answer within %s", tool, args, timeout)
	}
	return string(out), err
}

type realClock struct{}

func (realClock) Now() time.Time        { return time.Now() }
func (realClock) Sleep(d time.Duration) { time.Sleep(d) }
