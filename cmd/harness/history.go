package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/sailry/sailry-harness/sdk/kernel"
)

func traces(path, prefix string, visit func(io.Reader) error) error {
	if path == "" {
		path = os.Getenv("SAILRY_TRACE_DIR")
	}
	if path == "" {
		return errors.New("set SAILRY_TRACE_DIR at startup or supply a capture path")
	}
	stat, err := os.Stat(path)
	if err != nil {
		return err
	}
	files := []string{path}
	if stat.IsDir() {
		items, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		files = nil
		for _, item := range items {
			if ok, _ := filepath.Match(prefix+"-*.jsonl", item.Name()); ok && item.Type().IsRegular() {
				files = append(files, filepath.Join(path, item.Name()))
			}
		}
	}
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		err = visit(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// history reads recorded deliveries without starting a product or replaying calls.
func history(args []string, out, stderr io.Writer) int {
	f := flag.NewFlagSet("event history", flag.ContinueOnError)
	f.SetOutput(stderr)
	name := f.String("name", "", "exact event name")
	owner := f.String("module", "", "owner module ID")
	js := f.Bool("json", false, "write JSON Lines")
	if err := f.Parse(args); err != nil || f.NArg() > 1 {
		return 2
	}
	count := 0
	enc := json.NewEncoder(out)
	err := traces(f.Arg(0), "deliveries", func(r io.Reader) error {
		scan := bufio.NewScanner(r)
		for n := 1; scan.Scan(); n++ {
			var d kernel.Delivery
			if json.Unmarshal(scan.Bytes(), &d) != nil || d.Name == "" || d.Order < 1 || d.Elapsed < 0 {
				return fmt.Errorf("invalid delivery at line %d", n)
			}
			if *name != "" && *name != d.Name || *owner != "" && *owner != d.Owner {
				continue
			}
			count++
			if *js {
				if err := enc.Encode(d); err != nil {
					return err
				}
				continue
			}
			if _, err := fmt.Fprintf(out, "%s #%d -> %s listener=%s %s failed=%t isolated=%t\n", d.Name, d.Order, d.Owner, d.Listener, d.Elapsed, d.Failed, d.Isolated); err != nil {
				return err
			}
		}
		return scan.Err()
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if count == 0 {
		fmt.Fprintln(stderr, "no matching delivery")
		return 1
	}
	return 0
}
