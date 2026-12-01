//go:build windows

package procs

import (
	"os/exec"
	"strconv"
	"syscall"
)

const createNoWindow = 0x08000000

// 不要為每個子程序跳出黑色主控台視窗。
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// 用 taskkill /T 結束整個程序樹（例如 claude.cmd → node.exe）。
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	setProcAttr(k)
	if err := k.Run(); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}
