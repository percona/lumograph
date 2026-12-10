//go:build tools

// Keeps gopkg.in/yaml.v3 in go.mod for the generator (rebuild-config.go) without
// linking it into the lumograph binary.

package main

import (
	_ "gopkg.in/yaml.v3"
)
