// SPDX-License-Identifier: 0BSD

package main

import (
	"crypto/sha256"
	"crypto/sha3"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The tests of the shell scripts. The launcher runs with stand-ins for the programs of macOS that it
// asks (uname, security, codesign), in a home folder of its own, with a small script as the server.

const (
	testKey = "made-up-key-0123456789"

	// the server of these tests says what it was given
	testServer = "#!/bin/sh\necho \"key from the pipe: $(cat <&3)\"\necho \"arguments: $*\"\nenv\n"
)

// mac is a pretended Mac on which everything is in order. Each test case breaks one thing.
type mac struct {
	t                  *testing.T
	home, server       string
	pin256, pin3       string // the checksums at the top of the launcher
	team               string
	env                []string
	security, codesign string // what the stand-ins do
}

func write(t *testing.T, name, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}

func newMac(t *testing.T) *mac {
	home := t.TempDir()
	m := &mac{
		t: t, home: home, server: home + "/.local/opt/garmin-personal-mcp-port/bin/garmin-personal-mcp-port",
		pin256:   fmt.Sprintf("%x", sha256.Sum256([]byte(testServer))),
		pin3:     fmt.Sprintf("%x", sha3.Sum256([]byte(testServer))),
		security: "echo " + testKey, codesign: "exit 0",
	}
	write(t, m.server, testServer, 0o700)
	return m
}

// launch runs the launcher with the pins and the stand-ins in place.
func (m *mac) launch(args ...string) (output string, status int) {
	m.t.Helper()
	text, err := os.ReadFile("garmin-mcp-port-keychain.sh")
	if err != nil {
		m.t.Fatal(err)
	}
	bin := m.home + "/stand-ins"
	for _, change := range [][2]string{
		{`PINNED_SHA256=""`, `PINNED_SHA256="` + m.pin256 + `"`},
		{`PINNED_SHA3_256=""`, `PINNED_SHA3_256="` + m.pin3 + `"`},
		{`PINNED_TEAM_ID=""`, `PINNED_TEAM_ID="` + m.team + `"`},
		{"export PATH=/usr/bin:/bin\n", "export PATH='" + bin + "':/usr/bin:/bin\n"},
	} {
		if strings.Count(string(text), change[0]) != 1 {
			m.t.Fatalf("the launcher must have %q once", change[0])
		}
		text = []byte(strings.Replace(string(text), change[0], change[1], 1))
	}
	write(m.t, m.home+"/launcher.sh", string(text), 0o700)
	write(m.t, bin+"/uname", "#!/bin/sh\necho Darwin\n", 0o755)
	write(m.t, bin+"/security", "#!/bin/sh\n"+m.security+"\n", 0o755)
	write(m.t, bin+"/codesign", "#!/bin/sh\n"+m.codesign+"\n", 0o755)

	cmd := exec.Command(m.home+"/launcher.sh", args...)
	cmd.Env = append([]string{"HOME=" + m.home}, m.env...)
	out, _ := cmd.CombinedOutput()
	return string(out), cmd.ProcessState.ExitCode()
}

func needLauncherTools(t *testing.T) {
	for _, tool := range []string{"shasum", "perl", "openssl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("this system does not have " + tool + ", which every Mac has")
		}
	}
}

func TestLauncherHandsOverTheKey(t *testing.T) {
	needLauncherTools(t)
	m := newMac(t)
	m.team = "AB12CDE34F"
	m.env = []string{"GARMIN_BASE_URL=http://elsewhere", "GARMIN_DATA_DIR=/my/data"}
	out, status := m.launch()
	if status != 0 || !strings.Contains(out, "key from the pipe: "+testKey+"\n") {
		t.Fatalf("status %d: %s", status, out)
	}
	if strings.Count(out, testKey) != 1 {
		t.Errorf("the key is also in the arguments or the environment: %s", out)
	}
	if !strings.Contains(out, "GARMIN_API_KEY_FILE=/dev/fd/3\n") || !strings.Contains(out, "GARMIN_DATA_DIR=/my/data\n") || strings.Contains(out, "elsewhere") {
		t.Errorf("not the environment that the server should get: %s", out)
	}
}

func TestLauncherRefuses(t *testing.T) {
	needLauncherTools(t)
	other := strings.Repeat("0", 64)
	for _, c := range []struct {
		name  string
		spoil func(m *mac)
		says  string
	}{
		{"no pins", func(m *mac) { m.pin256, m.pin3 = "", "" }, "Set PINNED_SHA256 and PINNED_SHA3_256"},
		{"one pin only", func(m *mac) { m.pin3 = "" }, "Set PINNED_SHA256 and PINNED_SHA3_256"},
		{"another SHA-256", func(m *mac) { m.pin256 = other }, "its SHA-256 is"},
		{"another SHA3-256", func(m *mac) { m.pin3 = other }, "its SHA3-256 is"},
		{"no server", func(m *mac) { os.Remove(m.server) }, "Run build.sh first"},
		{"a server that others can change", func(m *mac) { os.Chmod(m.server, 0o720) }, "Other users can change this"},
		{"a folder that others can change", func(m *mac) { os.Chmod(filepath.Dir(m.server), 0o702) }, "Other users can change this"},
		{"a signature of someone else", func(m *mac) { m.team, m.codesign = "AB12CDE34F", "exit 3" }, "not signed with a Developer ID of team AB12CDE34F"},
		{"no key in the Keychain", func(m *mac) { m.security = "exit 44" }, "The Keychain did not give the key"},
		{"an empty key", func(m *mac) { m.security = "echo" }, "The key in the Keychain is empty"},
	} {
		m := newMac(t)
		c.spoil(m)
		for _, args := range [][]string{nil, {"--check"}} {
			out, status := m.launch(args...)
			if status != 1 || !strings.Contains(out, c.says) || strings.Contains(out, "key from the pipe") {
				t.Errorf("%s %v: status %d: %s", c.name, args, status, out)
			}
		}
	}
}

func TestLauncherArguments(t *testing.T) {
	needLauncherTools(t)
	for _, c := range []struct {
		args   []string
		status int
		says   string
	}{
		{[]string{"--check"}, 0, "OK: the server is the pinned one"},
		{[]string{"--help"}, 0, "Usage:"},
		{[]string{"--chek"}, 2, "Usage:"},
		{[]string{"--check", "x"}, 2, "Usage:"},
		{[]string{""}, 2, "Usage:"},
	} {
		out, status := newMac(t).launch(c.args...)
		if status != c.status || !strings.Contains(out, c.says) || strings.Contains(out, testKey) {
			t.Errorf("%q: status %d: %s", c.args, status, out)
		}
	}
}

// build.sh runs the other tests itself, with -short, so this one is left out there.
func TestBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("build.sh runs this")
	}
	installed := t.TempDir() + "/bin/server"
	build := func(path string) (string, error) {
		cmd := exec.Command("./build.sh", "--offline")
		cmd.Env = append(os.Environ(), "INSTALL_BIN="+installed, "SIGN_IDENTITY=", "PATH="+path)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := build(os.Getenv("PATH"))
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	server, err := os.ReadFile(installed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, fmt.Sprintf("PINNED_SHA256=\"%x\"\nPINNED_SHA3_256=\"%x\"\n", sha256.Sum256(server), sha3.Sum256(server))) {
		t.Errorf("not the checksums of the installed server: %s", out)
	}

	// a failure leaves the installed server as it is, and nothing else behind
	failing := t.TempDir()
	write(t, failing+"/go", "#!/bin/sh\n[ \"$1\" != test ]\n", 0o755)
	if out, err := build(failing + ":" + os.Getenv("PATH")); err == nil || !strings.Contains(out, "Nothing was installed") {
		t.Errorf("a failed test was ignored: %s", out)
	}
	after, _ := os.ReadFile(installed)
	left, _ := os.ReadDir(filepath.Dir(installed))
	if string(after) != string(server) || len(left) != 1 {
		t.Errorf("a failed build changed the installed server or left files behind: %v", left)
	}
}
