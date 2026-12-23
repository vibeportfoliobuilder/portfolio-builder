package pbcli

// benchscripts_test.go - the /model-bench scripts (scripts/bench, stdlib-only Python) run their own
// unit tests here, so make test covers them. Skipped where python3 is not installed.

import (
	"os/exec"
	"testing"
)

func TestBenchScripts(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	// -I: no user site or environment; -B: no __pycache__ in the tree.
	out, err := exec.Command(py, "-I", "-B", "-m", "unittest", "discover", "-s", "../../scripts/bench", "-p", "test_*.py").CombinedOutput()
	if err != nil {
		t.Fatalf("scripts/bench tests: %v\n%s", err, out)
	}
}
