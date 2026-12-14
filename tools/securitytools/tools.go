//go:build tools

// Package securitytools pins the Go security scanners the CI workflows install.
// go.sum records their hashes, so `go install` in the workflows is verified against it
// instead of trusting a bare version tag, and Dependabot (gomod, /tools/securitytools) keeps them current.
package securitytools

import (
	_ "github.com/securego/gosec/v2/cmd/gosec"
	_ "golang.org/x/vuln/cmd/govulncheck"
)
