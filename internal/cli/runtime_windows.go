//go:build windows

package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func hideConsole(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} }

func hideSecretInput(input io.Reader) (func(), error) {
	f, ok := input.(*os.File)
	if !ok {
		return func() {}, nil
	} // In-memory scripted input does not echo.
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("could not access key input")
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return func() {}, nil
	} // Redirected pipe.
	handle := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(handle, &mode) != nil || windows.SetConsoleMode(handle, mode&^windows.ENABLE_ECHO_INPUT) != nil {
		return nil, fmt.Errorf("could not hide key input; open the NCade administrator console in a Windows terminal")
	}
	return func() { _ = windows.SetConsoleMode(handle, mode) }, nil
}
