// Command testrun-sweep <folder> <pid> records that folder is that of the test run whose shell is pid, and removes the
// cft.* folders beside it whose run is gone (testwatch.SweepFolders). make test-go runs it as it starts.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "testrun-sweep:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("want a folder and a pid, got %q", args)
	}
	pid, err := strconv.Atoi(args[1])
	if err != nil {
		return err
	}
	if err := testwatch.Record(args[0], pid); err != nil {
		return err
	}
	return testwatch.SweepFolders(filepath.Join(filepath.Dir(args[0]), "cft.*"))
}
