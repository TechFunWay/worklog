//go:build windows

package daemon

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestForceKillTerminatesProcess(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=TestWindowsForceKillHelper")
	cmd.Env = append(os.Environ(), "GO_WANT_WINDOWS_FORCE_KILL_HELPER=1")
	// 独立进程组 + 独立控制台，使旧的 CTRL_BREAK 路径可以成功发送事件；
	// helper 会忽略控制台事件，因此只有真正的 TerminateProcess 才能通过。
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NEW_CONSOLE}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	if err := forceKill(cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("forceKill did not terminate the Windows process")
	}
}

func TestWindowsForceKillHelper(t *testing.T) {
	if os.Getenv("GO_WANT_WINDOWS_FORCE_KILL_HELPER") != "1" {
		return
	}
	// SetConsoleCtrlHandler(NULL, TRUE) 忽略 Ctrl+C/Ctrl+Break。
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")
	_, _, _ = proc.Call(0, 1)
	time.Sleep(time.Minute)
	os.Exit(0)
}
