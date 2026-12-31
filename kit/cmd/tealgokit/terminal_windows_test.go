package main

import (
	"os/exec"
	"syscall"
	"testing"
)

const noSignals = "NOT RUN: a test on Windows cannot send the signals of a terminal"

func together(t *testing.T, _ *exec.Cmd) { t.Helper(); t.Skip(noSignals) }

func signalAll(*exec.Cmd, syscall.Signal) {}

// The tests of end_test.go, which use the terminals of Unix.
func TestQuestionEnds(t *testing.T) { t.Skip(noSignals) }
func TestLineEnds(t *testing.T)     { t.Skip(noSignals) }
func TestTypedWords(t *testing.T)   { terminal(t) }
