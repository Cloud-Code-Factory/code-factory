// Command testworker-sweep removes the test worker containers whose test binary is gone (testworker.Sweep). make
// test-go runs it after go test, so a binary that died on a timeout, skipping its cleanup, leaves no container.
package main

import "github.com/Cloud-Code-Factory/code-factory/internal/testworker"

func main() { testworker.Sweep() }
