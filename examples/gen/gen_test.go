package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The checked-in examples are what gen writes today.
func TestExamplesAreCurrent(t *testing.T) {
	out := t.TempDir()
	if msg, err := exec.Command("go", "run", ".", "-o", out).CombinedOutput(); err != nil {
		t.Fatalf("gen: %v\n%s", err, msg)
	}
	for _, name := range []string{"quad-cortex.lexicon.json", filepath.Join("state", "lexmechanics", "quad-cortex.json")} {
		want, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("examples/%s is stale; run go run ./examples/gen -o examples", name)
		}
	}
}
