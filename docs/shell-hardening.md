<!-- SPDX-License-Identifier: 0BSD -->
# Shell script hardening: standing instructions

You are Claude, working on shell scripts in this project. These rules come from another of the user's projects, where they were enforced on about sixty scripts and test files that install and maintain real machines. Most were written after something went wrong. Follow them for every script you write or change here. If a rule clashes with this project's own instructions, those win: say so once and go on.

How much applies:

- Every script: sections 1 to 6 and 9, plus static checks and an argument fuzzer (section 10).
- Scripts that run as root, run unattended, change a machine, or touch data that can't be recreated: everything.
- A one-line command the user runs once: none of it. Don't build a framework around it.

## 1. How to work

- Change what was asked and nothing else. Ask before touching a script that is the user's own work, not yours.
- Never skip, loosen or delete a check to get a pass. If a test is wrong, say so, fix it, and say what it now checks.
- When something fails, find the cause before running it again. "It passed the second time" is not a finding. If you blame the environment, show the evidence.
- Fix the class, not the instance: search every script for the same mistake, then add a check that refuses it from now on.
- Never edit a script while it runs. Commit, push, publish or permanently delete only when asked.
- Say plainly what you did not test, and on which system.

## 2. The shape of a script

- All code that runs goes in `main() { ... }`, and the last line is `main "$@"; exit`, on one line. All eight Bourne-type shells we tried read a script while running it, so a file overwritten in place reaches into the running copy. Wrapped, the whole script is read first.
- Long runs work from a copy of their folder taken as they start, and record which version they tested.
- `-h`, `--help`, `--usage`, `-V` and `--version` work wherever they stand, before anything is read, made or run. Help says what the script changes, its environment variables and its exit statuses.
- Exit 0 for done, 1 for failed (with the reason), 2 for bad usage. Errors go to stderr.
- `set -uo pipefail` always. Add `-e` with an ERR trap only where stopping at the first failure is right (installers). Scripts that must go on and report check each command themselves. Never rely on `-e` inside a function called from `if`, `&&` or `||`: it is off there.
- A sourced-only file refuses to be run directly (exit 2).
- Comments say why, not what. Every `shellcheck disable` carries its reason.
- Code shared by several scripts is one marked block, copied in by a tool, with a test that all copies are the same.

## 3. Input

- Treat arguments, environment variables, file contents, file names and command output as hostile. Check each value against what it may be (a pattern, a range, a length), never against a list of bad characters.
- Check everything before changing anything. A refusal exits before the script has made, written or called anything.
- Refusals say which value is wrong and what it must look like. They never repeat the value when it could be a secret.
- Quote every expansion. Where splitting is wanted, use an array, or say so in a comment.
- No `eval` on data. Pass values to other programs as arguments or on standard input, never pasted into their code.
- Reject leading zeros or use `10#$n`, and limit the length of a number before doing arithmetic.
- Use `LC_ALL=C` for sorting, matching ranges and reading other programs' messages.
- Python helpers run as `python3 -I`, from a quoted heredoc, with values in `sys.argv`.

## 4. Files and state

- Replace files atomically: write the new version in a private directory on the same file system, set its mode, check it, then `mv -f` it over the old one. No reader ever sees half a file.
- Temporary files come from `mktemp`, and a trap removes them on every way out. Never use a fixed name in `/tmp`.
- Every script is safe to run again. Each step sees that it is done, or repeats harmlessly. After a stop, say where it stopped, that nothing after it ran, and how to go on.
- Look for what the script needs (commands, space, OS version, privileges) before the first change.
- Read back what matters after writing it: as the program that will use it reads it, not as text.
- Before any `rm -rf`, make sure the variable can't be empty and the path is one the script made itself. Never delete by a pattern that could match something else.
- Know whether a path is a link before writing to it: `cp` onto a link can change the file behind it.

## 5. Running twice at once

- Assume the user will start it twice. Each run writes to a directory of its own; what they share is changed only under a lock.
- On Linux use `flock`: the kernel lets go when the holder dies. macOS has no `flock`; use the directory lock below.
- A lock whose holder is dead is taken over. One held by a live process never is, even when that process belongs to another user (`kill -0` fails for both, with different messages).

## 6. Network

- Every query over the network goes through one retry function: 5 tries in all, 3, 6, 12 and 24 seconds apart. That includes tests, fuzzers and tools, not just the main scripts. Never fewer than three tries, never without an end.
- One try is the query and the reading of its answer. An answer that doesn't parse is tried again.
- A definite answer is not retried: a 404, "no such release", a wrong hash, a bad signature.
- Every try has its own time limits (`curl --connect-timeout 20 -m 600`), uses HTTPS only (`--proto '=https' --tlsv1.2`) and fails on an HTTP error (`-f`).
- Make sure failure is visible. `apt-get update` exits 0 when it could fetch nothing, so always add `--error-on=any`. Before trusting any command's exit status, find out what it returns with no network.
- Say each failed try, and say when you give up. Never hide the reason in `/dev/null`.
- Downloads are retried, builds are not: split "download" from "install" so that a real build failure fails once.
- When a server says how long to wait (`Retry-After`, GitHub's rate limit), wait that long by the server's clock, up to a set limit.
- Local commands that only look like network commands carry a comment saying why they need no retry. A checker enforces all of this.

## 7. Trust and secrets

- Nothing downloaded is used unchecked: a pinned hash, or a signature from a key pinned by its published fingerprint. Never `curl | sh`. A mismatch is a refusal, never a retry.
- Take only the pinned key from a key file, in a scratch keyring. Pin container images by digest where you can. Compute your own pins on two machines, with both SHA-256 and SHA3-256.
- Everything that makes, stores or compares a checksum uses both SHA-256 and SHA3-256, and passes only when both match. That covers pins, manifests, downloads and read-backs. If a system lacks one of the two, add a way to compute it; never skip it quietly.
- Why two: neither is broken, and NIST sees no need to leave SHA-2. But signatures, HTTPS and transparency logs rest on RSA and elliptic curves, which are being replaced, and on December 2, 2026 the US government called for that to go faster, because AI companies had disclosed discoveries that affect some cryptography in use (it did not say which, and saw no immediate and widespread threat). That makes checksums carry more weight, so they should not depend on a single design either. SHA3-256 is built differently from SHA-256: what breaks one is unlikely to break the other. It is a second leg, not a "post-quantum" upgrade; say it that way.
- Secrets are typed by the user, never by you, and never put in chat.
- A secret travels in a file (mode 0600, made under `umask 077`), on standard input or as a service credential. Never in an argument, an environment variable, a URL, a log or an error message. An environment variable may name the file.
- Send a token only to the one host it is for. Remove copies on every way out, Ctrl-C included.
- Tests use made-up secrets, and check that none shows up in output, arguments, the environment or left-over files.

## 8. Long steps, signals and services

- A step that can hang says what it is doing and has a time limit. At the limit, stop it and everything it started (TERM, then KILL), and say it stalled. Silence for three hours was once a hung build.
- Bash runs a signal's trap only after the foreground command ends. Run long steps in the background and `wait` for them, so that Ctrl-C works at once.
- When stopped, a script stops what it started, marks its work unfinished, cleans up and ends by the same signal. After `exit 130` a calling script simply goes on.
- A stopped or broken run is never marked done, never replaces the last good result, and says that it has no result.
- Services run with the least they need: their own user, no capabilities, a read-only system, a system-call filter. Start each under a real systemd in a test: a sandbox that was never run is a guess. A failed service leaves a notice someone will see.
- Nothing listens on every address. Bind to localhost or to a named address, and check with `ss`.

## 9. Bash traps that caught us

Checked on bash 5.2 and on 3.2.57, the version macOS ships; the last one is not about bash.

- `cmd | head -1`, `| grep -q` and other readers that stop early make `cmd` fail with 141 under `pipefail`. In code whose status matters, read the pipe to its end.
- `a && b || c` runs `c` when `b` fails. Use `if`.
- `local x=$(cmd)` hides `cmd`'s status. Declare first, assign on the next line.
- A function's `local` variables are visible to everything it calls. Give helpers that run other commands names of their own, such as `_nr_try`.
- An EXIT trap runs after `main` has returned, so what it uses must be global.
- `$(...)` waits for every background child that still holds its output. Send that output elsewhere.
- `"${a[@]}"` on an empty array stops bash older than 4.4 under `set -u`. Write `${a[@]+"${a[@]}"}`.
- `declare` in a function makes a local variable. `declare -g` needs bash 4.2, and associative arrays need 4.0; macOS's bash has neither.
- macOS also has BSD versions of `sed`, `date`, `stat` and `find`. Test there, or stay within what both accept.

## 10. Tests

- Static checks on every script: `bash -n` (and `dash -n` or busybox for `sh` scripts), then ShellCheck. Errors block; look at every new warning.
- Every script has a fuzzer aimed at what it does, not just its arguments. A coverage check fails when a new script has none.
- Fuzz cases are seeded, and a failure prints its seed. They run as an unprivileged user in a scratch directory, and the expected result comes from an oracle written separately from the script.
- In every case check the exit status, what was run, what was written, what was left behind, and that bash itself printed no error.
- External commands are stand-ins placed first on PATH. They record each call, refuse calls they don't know, and fail at random or one at a time. They record sleeps, not perform them. Check afterwards that no real system tool was changed.
- Test the tests. Plant faults in the script one at a time, and make sure each is caught. If one isn't, either it changes nothing (say why) or the test is too weak. Give each checker a file of lines whose answers are known.
- Every bug gets a test that fails on the old version and passes on the new one.
- Test damage must be real damage: writing a fixed byte over random data changes nothing one time in 256. Flip its bits.
- Concurrency: start several copies at once. Use more than the smallest prime above (architectures × ways two runs can collide), and never fewer than 6.
- Run on every architecture and system the script is for, natively where possible. Emulation, a container and the cloud each hide or invent failures, so say where a result comes from.
- Results are lines of PASS, FAIL or NOTE with a count. A run that ends without a result says so.
- Ready means two full passes in a row with 0 failures on the same version. Any fix makes a new version, and the count starts again.

## 11. Releases and records

- Each release has one version string in every script: the UTC time and the commit it was made from. A manifest holds every file's SHA-256 and SHA3-256, and a command verifies it all.
- Check the files again after every copy to another machine.
- A commit message says what went wrong, what changed, what else it affects and how it was tested. One purpose per release.
- Write decisions down with their date and reason, so nobody undoes them by accident.

## 12. Instructions you give the user

- For each step say whether the order matters and why. If it doesn't, say what each order gains, and whether steps can run at the same time.
- Give full commands that can be pasted as they are. Say what a good result looks like, and what to do if it isn't.
- Report what passed, what failed and what was not tested, in that order.

## Before you say a script is done

Report on each line; "not done" with a reason is a valid answer.

1. Wrapped in `main`; help, version and exit statuses as in section 2.
2. Refuses bad input before doing anything.
3. Safe to run twice in a row, twice at once, and after Ctrl-C at any point.
4. Every network query retried, every download checked, no secret visible.
5. Static checks clean, fuzzers passing, planted faults caught.
6. Tested on: list the systems, architectures and bash versions, and what is still untested.

## Reference code

Tested on 26 Dec 2026 with bash 5.2 and 3.2.57 (Linux builds; not on macOS itself). Adapt the names, keep the structure.

### A script

```bash
#!/usr/bin/env bash
# keep-newest.sh: keep the newest COUNT lines of FILE. Changes FILE and nothing else.
SCRIPT_VERSION="0000-00-00T00:00:00Z"   # set when released
usage() { echo "Usage: keep-newest.sh [--dry-run] FILE COUNT"; }
bad_usage() { usage >&2; echo "keep-newest.sh: $1; try --help" >&2; exit 2; }
die() { echo "keep-newest.sh: $1" >&2; exit 1; }
T=''   # global on purpose: the EXIT trap runs after main has returned
# shellcheck disable=SC2329  # the traps call it
cleanup() { [ -z "$T" ] || rm -rf "$T"; T=''; }
# shellcheck disable=SC2329  # the signal traps call it
stopped() { trap '' INT TERM HUP; cleanup; trap - EXIT INT TERM HUP; kill -s "$1" $$; exit 1; }

main() {
  set -uo pipefail
  local a dry=0 file count
  for a in "$@"; do   # help wins wherever it stands, before anything is read, made or run
    case $a in
      -h|--help) usage; cat <<'HELP'
Keeps the newest COUNT lines (1 to 1000000) of FILE, a regular file. The new version is
written beside FILE and renamed over it, so FILE is always whole. Safe to run again.
  --dry-run   say what would change, change nothing
Exit status: 0 done; 1 failed (the reason is printed, FILE is unchanged); 2 bad usage.
HELP
        exit 0 ;;
      --usage) usage; exit 0 ;;
      -V|--version) echo "keep-newest.sh $SCRIPT_VERSION"; exit 0 ;;
    esac
  done
  if [ "${1-}" = --dry-run ]; then dry=1; shift; fi
  [ $# -eq 2 ] || bad_usage "FILE and COUNT are needed"
  file=$1 count=$2
  case $file in ''|-*) bad_usage "FILE is empty or starts with -" ;; esac
  case $count in ''|0*|*[!0-9]*|????????*) bad_usage "COUNT must be a whole number from 1 to 1000000" ;; esac
  [ "$count" -le 1000000 ] || bad_usage "COUNT must be a whole number from 1 to 1000000"
  if [ ! -f "$file" ] || [ -L "$file" ]; then die "FILE is not a regular file"; fi
  if [ "$dry" = 1 ]; then echo "would keep the newest $count lines"; exit 0; fi

  trap cleanup EXIT
  trap 'stopped INT' INT; trap 'stopped TERM' TERM; trap 'stopped HUP' HUP
  # a directory of its own beside FILE: the same file system, so the rename is atomic
  T=$(mktemp -d "$(dirname "$file")/.keep-newest.XXXXXX") || die "could not make a directory beside FILE"
  cp -p "$file" "$T/new" || die "could not copy FILE"   # so the new file keeps its mode
  tail -n "$count" "$file" > "$T/new" || die "could not write the new version"
  mv -f "$T/new" "$file" || die "could not replace FILE"
  echo "kept the newest $count lines"
}
main "$@"; exit
```

### Retries

With `-o` the command runs in a subshell, so variables it sets are lost.

```bash
NET_TRIES=5 NET_WAIT=3 NET_WAIT_MAX=60   # fixed here, not read from the environment
net_sleep() { sleep "$1"; }              # tests replace this one and record the waits
net_retry() {  # [-o] [-k CODES] WHAT CMD...: run CMD until it exits 0, or with one of CODES (a definite answer)
               # -o: CMD's output is the answer, so only the last try's output is passed on
  local _nr_buf=0 _nr_keep=, _nr_what _nr_try=1 _nr_wait _nr_rc=0 _nr_out=   # names of its own: CMD sees them
  while :; do
    case ${1-} in -o) _nr_buf=1; shift ;; -k) _nr_keep=,${2-},; shift 2 ;; *) break ;; esac
  done
  _nr_what=${1-}; shift
  (( $# )) || { echo "net_retry: nothing to run for '$_nr_what'" >&2; return 2; }
  _nr_wait=$NET_WAIT
  while :; do
    if (( _nr_buf )); then _nr_out=$("$@") && _nr_rc=0 || _nr_rc=$?; else "$@" && _nr_rc=0 || _nr_rc=$?; fi
    if [[ $_nr_rc == 0 || $_nr_keep == *",$_nr_rc,"* ]]; then
      if (( _nr_buf )) && [[ -n $_nr_out ]]; then printf '%s\n' "$_nr_out"; fi
      return "$_nr_rc"
    fi
    if (( _nr_try >= NET_TRIES )); then echo "$_nr_what: failed $_nr_try times (exit $_nr_rc); giving up" >&2; return "$_nr_rc"; fi
    echo "$_nr_what: try $_nr_try of $NET_TRIES failed (exit $_nr_rc); trying again in ${_nr_wait}s" >&2
    net_sleep "$_nr_wait"
    _nr_try=$((_nr_try + 1)); _nr_wait=$((_nr_wait * 2)); if (( _nr_wait > NET_WAIT_MAX )); then _nr_wait=$NET_WAIT_MAX; fi
  done
}
```

Use: `net_retry "download the list" curl -fsS --proto '=https' --tlsv1.2 --connect-timeout 20 -m 600 -o "$T/list" "$url"`

### A lock where there is no flock

```bash
dl_dead() { local o; o=$(LC_ALL=C; export LC_ALL; kill -0 "$1" 2>&1) && return 1; case $o in *"No such process"*) return 0 ;; esac; return 1; }
dl_break() {  # DIR PID: remove the lock DIR if it still belongs to PID, a holder that is gone (PID empty: it
              # died before writing it, so the lock must be a minute old). Breakers take turns (DIR.break).
  if mkdir "$1.break" 2>/dev/null; then
    if [ "$(cat "$1/pid" 2>/dev/null)" = "$2" ] && { [ -n "$2" ] || [ -n "$(find "$1" -maxdepth 0 -mmin +1 2>/dev/null)" ]; }; then rm -rf "$1"; fi
    rmdir "$1.break" 2>/dev/null; return 0
  fi
  [ -n "$(find "$1.break" -maxdepth 0 -mmin +1 2>/dev/null)" ] && rm -rf "$1.break"
  return 1
}
dl_lock() {  # DIR TRIES: take the lock DIR (mkdir is atomic); TRIES attempts 0.2 s apart (1: no wait)
  local i=0 pid
  while ! mkdir "$1" 2>/dev/null; do
    pid=$(cat "$1/pid" 2>/dev/null)
    if { [ -n "$pid" ] && dl_dead "$pid"; } || { [ -z "$pid" ] && [ -n "$(find "$1" -maxdepth 0 -mmin +1 2>/dev/null)" ]; }; then
      dl_break "$1" "$pid" && continue
    fi
    i=$((i + 1)); [ "$i" -lt "$2" ] || return 1; sleep 0.2
  done
  echo $$ > "$1/pid"
}
dl_unlock() { [ "$(cat "$1/pid" 2>/dev/null)" = "$$" ] && rm -rf "$1"; return 0; }
```

### An argument fuzzer

Written for the script above; its pool, stand-ins and oracle are what you adapt. Run it as an ordinary user, not root. Planted faults it catches: COUNT not checked, a leading zero allowed, help honored only first, a temporary directory made before the checks, `eval` on FILE, a refusal without a message, the wrong exit status, an unset variable, an option taken as FILE.

```bash
#!/usr/bin/env bash
# fuzz-args.sh SCRIPT: random arguments. Any that must be refused must end with the right status, say
# why, run nothing, write nothing, and draw no error from bash itself. FUZZ_SEED replays a failure.
main() {
  local s n=${FUZZ_N:-40} seed=${FUZZ_SEED:-1} d i rc want a why argv
  if [ $# -ne 1 ] || [ ! -f "$1" ]; then echo "Usage: fuzz-args.sh SCRIPT" >&2; exit 2; fi
  s=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
  d=$(mktemp -d) || exit 1
  mkdir "$d/bin" "$d/cases"
  for a in curl ssh rm mv cp mktemp tail; do   # stand-ins that only record that they ran
    printf '#!/bin/sh\necho "%s $*" >> "%s/calls"\n' "$a" "$d" > "$d/bin/$a"; chmod 755 "$d/bin/$a"
  done
  python3 -I - "$seed" "$n" "$d" <<'PY'
import random, sys
r = random.Random(int(sys.argv[1])); n = int(sys.argv[2]); d = sys.argv[3]
pool = [b"", b"-", b"--", b"-x", b"--help", b"-V", b"--dry-run", b"--HELP", b"0", b"08", b"-1", b"9" * 40, b"5", b"5",
        b"notes.txt", b"notes.txt", b"../../etc/passwd", b"*", b"[", b"\n", b"a\nb", b"\\", b"%s%n", b"\xff\xfe", b"x" * 5000]
pool += [t % d.encode() for t in (b"$(touch %s/pwned)", b"`touch %s/pwned`", b"; touch %s/pwned")]
for c in range(n):
    open("%s/cases/%d" % (d, c), "wb").write(b"".join(r.choice(pool) + b"\0" for _ in range(r.randint(0, 4))))
PY
  for ((i = 0; i < n; i++)); do
    argv=(); while IFS= read -r -d '' a; do argv[${#argv[@]}]=$a; done < "$d/cases/$i"
    # the oracle: help anywhere 0; FILE COUNT with COUNT 5 is good usage (FILE missing: 1); the rest 2
    want=2; for a in ${argv[@]+"${argv[@]}"}; do case $a in -h|--help|--usage|-V|--version) want=0 ;; esac; done
    set -- ${argv[@]+"${argv[@]}"}; [ "${1-}" != --dry-run ] || shift
    if [ "$want" = 2 ] && [ $# -eq 2 ] && [ "$2" = 5 ]; then
      case $1 in notes.txt) continue ;; ''|-*) ;; *) want=1 ;; esac   # notes.txt 5 would really run
    fi
    rm -rf "$d/w" "$d/calls"; mkdir "$d/w"; echo one > "$d/w/notes.txt"
    (cd "$d/w" && PATH="$d/bin:/usr/bin:/bin" "$BASH" "$s" ${argv[@]+"${argv[@]}"} < /dev/null > "$d/o" 2> "$d/e"); rc=$?
    why=
    [ "$rc" = "$want" ] || why="exit $rc, expected $want"
    [ ! -e "$d/pwned" ] || why="an argument was run"
    [ ! -e "$d/calls" ] || why="ran $(head -n 1 "$d/calls") before refusing"
    if [ "$(ls -A "$d/w")" != notes.txt ] || [ "$(cat "$d/w/notes.txt")" != one ]; then why="changed files before refusing"; fi
    if [ "$want" != 0 ] && [ ! -s "$d/e" ]; then why="refused without a word"; fi
    ! grep -qE ': line [0-9]+: |unbound variable|syntax error' "$d/e" || why="bash error: $(head -n 1 "$d/e")"
    if [ -n "$why" ]; then
      echo "FAIL  case $i (FUZZ_SEED=$seed): $why"; printf ' %q' ${argv[@]+"${argv[@]}"} | cut -c1-300
      rm -rf "$d"; exit 1
    fi
  done
  rm -rf "$d"; echo "PASS  $n random argument lists (seed $seed)"
}
main "$@"; exit
```