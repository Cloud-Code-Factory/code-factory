// Command fakegh stands in for GitHub's `gh` in tests: internal/testharness/fakegithub, run as a program.
package main

import "github.com/Cloud-Code-Factory/code-factory/internal/testharness/fakegithub"

func main() { fakegithub.Main() }
