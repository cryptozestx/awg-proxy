package main

import "testing"

func TestShouldRunCLIDispatchesTunnelWorkerArgs(t *testing.T) {
	if !shouldRunCLI([]string{"awg-proxy-gui", "tunnel", "-c", "current.conf"}) {
		t.Fatalf("shouldRunCLI returned false for tunnel worker args")
	}
}

func TestShouldRunCLILeavesGUIEntrypointsAlone(t *testing.T) {
	for _, args := range [][]string{
		{"awg-proxy-gui"},
		{"awg-proxy-gui", "gui"},
		{"awg-proxy-gui", "-psn_0_12345"},
	} {
		if shouldRunCLI(args) {
			t.Fatalf("shouldRunCLI(%v) returned true, want false", args)
		}
	}
}
