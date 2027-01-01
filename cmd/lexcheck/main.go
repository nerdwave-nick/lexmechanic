// Command lexcheck checks lexicons and enlistments against the lexmechanic
// contract (SPEC.md): layout, paths, facets and omens, reserved names, and
// an enlistment's file name.
//
//	lexcheck FILE.json...
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/nerdwave-nick/lexmechanic"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: lexcheck FILE.json...")
		os.Exit(2)
	}
	failed := false
	for _, name := range os.Args[1:] {
		if err := check(name); err != nil {
			for _, line := range strings.Split(err.Error(), "\n") {
				fmt.Printf("%s: %s\n", name, line)
			}
			failed = true
			continue
		}
		fmt.Printf("%s: ok\n", name)
	}
	if failed {
		os.Exit(1)
	}
}

// check decodes a file as an enlistment when it has a "binary" or
// "enlisted" key, otherwise as a lexicon, and checks it.
func check(name string) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return err
	}
	_, hasBinary := keys["binary"]
	_, hasEnlisted := keys["enlisted"]
	if hasBinary || hasEnlisted {
		var e lexmechanic.Enlistment
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		return e.Check(name)
	}
	var l lexmechanic.Lexicon
	if err := json.Unmarshal(data, &l); err != nil {
		return err
	}
	return l.Check()
}
