// Package testdata supplies the source shared by the examples and test builds.
package testdata

import _ "embed"

//go:embed testprog/main.go
var ExampleSource []byte
