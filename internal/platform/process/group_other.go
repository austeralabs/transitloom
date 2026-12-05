//go:build !unix

package process

import "os/exec"

func killGroup(*exec.Cmd) {}
