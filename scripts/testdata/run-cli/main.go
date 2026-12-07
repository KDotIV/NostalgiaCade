// A harmless launcher-test process. It records invocation details, never opens
// cabinet storage, and can return a requested exit code.
package main

import (
	"encoding/json"
	"os"
	"strconv"
)

func main() {
	trace, err := os.OpenFile(os.Getenv("NCADE_RUN_TEST_TRACE"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		os.Exit(99)
	}
	err = json.NewEncoder(trace).Encode(struct {
		Name      string   `json:"name"`
		DataDir   string   `json:"dataDir"`
		Arguments []string `json:"arguments"`
	}{"cli", os.Getenv("NCADE_DATA_DIR"), os.Args[1:]})
	closeErr := trace.Close()
	if err != nil || closeErr != nil {
		os.Exit(99)
	}
	code, _ := strconv.Atoi(os.Getenv("NCADE_RUN_TEST_CLI_EXIT"))
	os.Exit(code)
}
