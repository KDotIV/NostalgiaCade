//go:build !windows

package cli

import (
	"fmt"
	"io"
	"os/exec"
)

func hideConsole(cmd *exec.Cmd) {}

func savedDataDir() string { return "" }

func hideSecretInput(io.Reader) (func(), error) {
	return nil, fmt.Errorf("saved credentials are supported on Windows; configure NCADE_CATALOG_API_URL and NCADE_CATALOG_API_TOKEN through your secret manager on this platform")
}
