package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/sailry/sailry-harness/sdk/runtime"
)

// trace streams JSON Lines so large diagnostic captures need no in-memory index.
func trace(args []string, out, stderr io.Writer) int {
	f := flag.NewFlagSet("trace", flag.ContinueOnError)
	f.SetOutput(stderr)
	turn := f.String("turn", "", "opaque turn identifier")
	asJSON := f.Bool("json", false, "write JSON Lines")
	list := f.Bool("list", false, "list available turn IDs")
	if err := f.Parse(args); err != nil || (*turn == "") != *list || f.NArg() > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	found := false
	seen := map[string]bool{}
	err := traces(f.Arg(0), "turn", func(r io.Reader) error {
		if *list {
			scan := bufio.NewScanner(r)
			for scan.Scan() {
				var step runtime.Step
				if json.Unmarshal(scan.Bytes(), &step) != nil || step.Turn == "" || step.Phase == "" {
					return errors.New("invalid turn record")
				}
				if seen[step.Turn] {
					continue
				}
				seen[step.Turn] = true
				found = true
				if *asJSON {
					if err := json.NewEncoder(out).Encode(step.Turn); err != nil {
						return err
					}
				} else if _, err := fmt.Fprintln(out, step.Turn); err != nil {
					return err
				}
			}
			return scan.Err()
		}
		err := readTrace(r, out, *turn, *asJSON)
		if errors.Is(err, errMissingTurn) {
			return nil
		}
		if err == nil {
			found = true
		}
		return err
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if !found {
		fmt.Fprintln(stderr, errMissingTurn)
		return 1
	}
	return 0
}

var errMissingTurn = errors.New("turn not present in trace")

func readTrace(r io.Reader, w io.Writer, turn string, asJSON bool) error {
	scanner := bufio.NewScanner(r)
	enc := json.NewEncoder(w)
	found := false
	for line := 1; scanner.Scan(); line++ {
		var s runtime.Step
		if json.Unmarshal(scanner.Bytes(), &s) != nil || s.Turn == "" || s.Phase == "" || s.Elapsed < 0 {
			return fmt.Errorf("invalid trace record at line %d", line)
		}
		if s.Turn != turn {
			continue
		}
		found = true
		if asJSON {
			if err := enc.Encode(s); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(w, "%s %s %s failed=%t\n", s.Phase, s.Owner, s.Elapsed, s.Failed); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !found {
		return errMissingTurn
	}
	return nil
}
