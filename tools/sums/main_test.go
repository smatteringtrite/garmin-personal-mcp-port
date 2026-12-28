// SPDX-License-Identifier: 0BSD

package main

import (
	"os"
	"testing"
)

func put(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The checksums of "abc" that the standards give, FIPS 180-4 and FIPS 202.
func TestKnownSums(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "abc", "abc")
	sha, sha3sum, err := sums("abc")
	if err != nil || sha != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" ||
		sha3sum != "3a985da74fe225b2045c172d6bd390bd855f086e3e9d525b46bfe24511431532" {
		t.Error(sha, sha3sum, err)
	}
}

func TestCheckSeesEveryChange(t *testing.T) {
	changes := map[string]func(){
		"a changed file":         func() { put(t, "a", "other") },
		"a new file":             func() { put(t, "c", "") },
		"a missing file":         func() { os.Remove("b") },
		"a wrong SHA-256 only":   func() { put(t, list256, "") },
		"a wrong SHA3-256 only":  func() { put(t, list3, "") },
		"a list that is missing": func() { os.Remove(list3) },
	}
	for name, change := range changes {
		t.Chdir(t.TempDir())
		put(t, "a", "1")
		put(t, "b", "2")
		if err := write(); err != nil {
			t.Fatal(err)
		}
		if err := check(); err != nil {
			t.Fatal(err)
		}
		change()
		if check() == nil {
			t.Error("not noticed:", name)
		}
	}
}
