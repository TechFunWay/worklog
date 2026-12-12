//go:build !windows

package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func configureBackground(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func processRunning(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func processExecutable(pid int) string {
	if pid <= 0 {
		return ""
	}
	// Linux 的 /proc/<pid>/exe 是内核维护的精确可执行路径。
	if runtime.GOOS == "linux" {
		if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
			return strings.TrimSpace(exe)
		}
	}
	// macOS 的 ps comm 只有进程名；lsof 的 txt 文件记录可执行路径。
	if out, err := exec.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "txt", "-Fn").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "n") && strings.TrimSpace(strings.TrimPrefix(line, "n")) != "" {
				return strings.TrimSpace(strings.TrimPrefix(line, "n"))
			}
		}
	}
	// 最后回退到不含参数的可执行名，由 sameExecutable 做完整名称比较。
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func terminateProcess(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
func forceKill(pid int) error        { return syscall.Kill(pid, syscall.SIGKILL) }
