//go:build !windows

package proctest

import "testing"

const prelude = ""

func commandOf(_ testing.TB, script string) string { return script }
