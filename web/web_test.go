package web

import (
	"os/exec"
	"testing"
)

// TestAnchor runs the JavaScript tests of anchor.js, when node is installed.
func TestAnchor(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	if out, err := exec.Command(node, "--test", "test/anchor.test.mjs").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
