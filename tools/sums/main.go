// SPDX-License-Identifier: 0BSD

// sums prints, writes and checks SHA-256 and SHA3-256 checksums, with Go's standard library alone.
//
//	go run ./tools/sums FILE...   print both checksums of each file
//	go run ./tools/sums -write    write both lists, SHA256SUMS and SHA3-256SUMS, for all files here
//	go run ./tools/sums -check    compare all files here with both lists
//
// The README says why there are two.
package main

import (
	"crypto/sha256"
	"crypto/sha3"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const list256, list3 = "SHA256SUMS", "SHA3-256SUMS"

// notSource are names that belong to tools and not to the source, and the lists themselves.
var notSource = []string{".git", ".jj", "node_modules", ".DS_Store", list256, list3}

func sums(name string) (sha, sha3sum string, err error) {
	data, err := os.ReadFile(name)
	return fmt.Sprintf("%x", sha256.Sum256(data)), fmt.Sprintf("%x", sha3.Sum256(data)), err
}

// makeLists gives the text of both lists for the files below the current folder. A line is a checksum,
// two spaces and the name, as sha256sum and shasum write and read it.
func makeLists() (text256, text3 string, err error) {
	err = filepath.WalkDir(".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if slices.Contains(notSource, d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		sha, sha3sum, err := sums(name)
		text256 += sha + "  " + name + "\n"
		text3 += sha3sum + "  " + name + "\n"
		return err
	})
	return text256, text3, err
}

func write() error {
	text256, text3, err := makeLists()
	if err != nil {
		return err
	}
	if err := os.WriteFile(list256, []byte(text256), 0o644); err != nil {
		return err
	}
	return os.WriteFile(list3, []byte(text3), 0o644)
}

func check() error {
	text256, text3, err := makeLists()
	if err != nil {
		return err
	}
	var wrong []string
	for list, now := range map[string]string{list256: text256, list3: text3} {
		listed, err := os.ReadFile(list)
		if err != nil {
			return err
		}
		// a line that only one side has is a file that was changed, added or removed
		is, was := strings.Split(now, "\n"), strings.Split(string(listed), "\n")
		for _, line := range slices.Concat(is, was) {
			if !slices.Contains(is, line) || !slices.Contains(was, line) {
				_, name, _ := strings.Cut(line, "  ")
				wrong = append(wrong, name)
			}
		}
	}
	if len(wrong) > 0 {
		slices.Sort(wrong)
		return fmt.Errorf("not as in the lists: %s", strings.Join(slices.Compact(wrong), ", "))
	}
	fmt.Printf("%d files match both lists\n", strings.Count(text256, "\n"))
	return nil
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "-write":
		return write()
	case len(args) == 1 && args[0] == "-check":
		return check()
	case len(args) == 0 || strings.HasPrefix(args[0], "-"):
		return fmt.Errorf("usage: sums FILE... | -write | -check")
	}
	for _, name := range args {
		sha, sha3sum, err := sums(name)
		if err != nil {
			return err
		}
		fmt.Printf("%s  %s  %s\n", sha, sha3sum, name)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sums:", err)
		os.Exit(1)
	}
}
