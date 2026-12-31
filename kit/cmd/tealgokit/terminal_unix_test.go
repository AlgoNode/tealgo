//go:build unix

package main

import (
	"os/exec"
	"syscall"
	"testing"
)

// together makes a program and those that it starts a group, as a terminal does.
func together(_ *testing.T, c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func signalAll(c *exec.Cmd, s syscall.Signal) { syscall.Kill(-c.Process.Pid, s) }
