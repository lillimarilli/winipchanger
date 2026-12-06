package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"winipchanger/internal/network"
)

const (
	TaskName       = "WinIPChanger_Autostart"
	createNoWindow = 0x08000000
)

// IsEnabled checks whether the elevated logon task is registered in Windows Task Scheduler.
func IsEnabled() bool {
	cmd := exec.Command("schtasks", "/Query", "/TN", TaskName)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return cmd.Run() == nil
}

// SetEnabled enables or disables UAC-free autostart via Windows Task Scheduler (requesting UAC once if needed).
func SetEnabled(enable bool) error {
	if !network.IsElevated() {
		if enable {
			return network.RunSelfElevated("--enable-autostart")
		}
		return network.RunSelfElevated("--disable-autostart")
	}
	return SetEnabledDirect(enable)
}

// SetEnabledDirect runs schtasks directly (requires Administrator privileges).
func SetEnabledDirect(enable bool) error {
	if !enable {
		cmd := exec.Command("schtasks", "/Delete", "/TN", TaskName, "/F")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: createNoWindow,
		}
		_ = cmd.Run()
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}

	cmdLine := fmt.Sprintf(`schtasks /Create /TN "%s" /TR "\"%s\" --tray" /SC ONLOGON /RL HIGHEST /IT /F`, TaskName, exe)
	cmd := exec.Command("schtasks")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
		CmdLine:       cmdLine,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	}
	return nil
}
