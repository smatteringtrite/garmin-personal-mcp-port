# garmin-personal-mcp-port

A Go port of [indaco/garmin-personal-mcp](https://github.com/indaco/garmin-personal-mcp) 0.20.0. It
lets an AI assistant read your own Garmin data through Garmin's official Connect Personal API. It only
reads, runs on your computer, talks over stdin and stdout, and is one static binary.

Not affiliated with Garmin or with the authors of the original.

## Why it exists

The original does more and is easier to set up. If that is what you need, use it. This port is for
people who would rather have:

- *One binary that can be pinned.* No Node.js, no npm. The launcher starts exactly the binary you
  built, or nothing.
- *A key that stays in the Keychain.* On macOS the API key reaches the server through a pipe, never
  through a file, an argument or an environment variable.
- *Something you can check yourself.* Every dependency is in this repository. It builds, tests and
  verifies without a network.

## What is in it

- All 15 data tools of 0.20.0 and its four review prompts (run, strength, swim, ride), with the same
  names and the same answers. [docs/differences.md](docs/differences.md) lists the exceptions.
- Not in it: the dashboard and year card (7 tools), the other 12 prompts, the skills, the commands
  (`setup`, `doctor`, `info`, `refresh`, `schedule`, `year-card`) and the remote server.

The version is the original's plus a count: `0.20.0-go.2` is the second port of 0.20.0.

## What you need

- A [Personal API key](https://connect.garmin.com/app/settings/personalApiToken) from Garmin.
- *macOS* 13 or later, or *Linux* 3.2 or later on any processor that Go supports. glibc or musl makes
  no difference: the binary uses no C library.
- [Go](https://go.dev/dl/) 1.27 or later, preferably the newest patch release.
- On macOS, Apple's command line tools: `xcode-select --install`.
- bash 3.2 or later. The one in macOS is enough; on Alpine, `apk add bash`.
- To clone: Git 2.30 or later, or jj 0.48 or later. This is a SHA-256 repository, which older versions
  cannot read.
- Only for the comparison with the original: Node.js 22 or later.

## Verify

```sh
go run ./tools/sums -check
go test ./...
```

The first compares every file with `SHA256SUMS` and `SHA3-256SUMS`, the second tests the server and the
scripts. Good results are `... files match both lists` and `ok`. Neither needs a network.

Without Go, `shasum -a 256 -c SHA256SUMS` (macOS) or `sha256sum -c SHA256SUMS` (Linux) checks the
first list, and OpenSSL 3 prints the other checksum: `openssl dgst -sha3-256 FILE`.

## Build and install on macOS

1. Build. Leave out `SIGN_IDENTITY` if you have no Developer ID certificate.

   ```sh
   SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)" ./build.sh
   ```

   It tests, builds, signs and installs to `~/.local/opt/garmin-personal-mcp-port/bin/`. Its last two
   lines are the pins: `PINNED_SHA256="..."` and `PINNED_SHA3_256="..."`.
2. Install the launcher.

   ```sh
   mkdir -p ~/.local/bin && install -m 700 garmin-mcp-port-keychain.sh ~/.local/bin/
   ```

   Put the two lines at the top of the installed launcher, in place of the empty ones. If you signed,
   set `PINNED_TEAM_ID` too.
3. Store the key. The command asks for it, so that it stays out of your shell's history.

   ```sh
   security add-generic-password -U -s garmin-personal-api-key -a "$USER" -w
   ```

   macOS cuts what you paste there at 128 characters, and Garmin's keys can be longer. If yours is, run
   the command anyway. Then open the item `garmin-personal-api-key` in Keychain Access (Spotlight finds
   the app) and paste the whole key over the cut one. Step 4 says how long the stored key is.

   If macOS rejects your password there, or the change does not stick, your login keychain may be out of
   sync: it still has an older password than your Mac. Change your login password in System Settings,
   under Users & Groups. The keychain's password then changes with it, which it does not if an
   administrator resets your password for you. If that does not help, follow
   [Apple's guide](https://support.apple.com/guide/keychain-access/kyca2429/mac). Its last resort,
   resetting the keychain, deletes every password in it.
4. Test everything. This starts no server and never shows the key.

   ```sh
   ~/.local/bin/garmin-mcp-port-keychain.sh --check
   ```
5. Add it to your MCP client, with your own path, and restart the client.

   ```json
   {"mcpServers": {"garmin-personal": {"command": "/Users/you/.local/bin/garmin-mcp-port-keychain.sh"}}}
   ```

Steps 1 to 3 can be done in any order, if the pins go in after the build. Step 4 needs all three. After
a later build, only the two pins change.

## Build and install on Linux

```sh
./build.sh
mkdir -p ~/.config/garmin-mcp
(umask 077 && read -rs KEY && printf '%s\n' "$KEY" > ~/.config/garmin-mcp/api-key)
```

The last line waits for the key without showing it: paste it and press Enter.

In your MCP client, the command is `~/.local/opt/garmin-personal-mcp-port/bin/garmin-personal-mcp-port`,
written as an absolute path. `GARMIN_API_KEY_FILE` can name another file for the key.

## Without a network

`./build.sh --offline` builds from `vendor/` and asks nobody. You then miss three checks: that
`vendor/` is what Go's public checksum database has, that no known vulnerability is in the code, and,
on macOS, Apple's timestamp in the signature. The same source, Go version and system give the same
binary with or without a network, as long as you do not sign it: a signature with a timestamp gives
new checksums each time.

## Why two checksums

A checksum answers one question: is this the file I checked before? Everything here that makes or
compares checksums uses both SHA-256 and SHA3-256, and a file passes only if both match.

- *Why checksums, when files can be signed?* Code signatures, HTTPS and Go's checksum database all
  rest on RSA or elliptic curves, which quantum computers are expected to break and which are being
  replaced. On December 2, 2026 the US government
  [called for upgrades to go faster](https://www.whitehouse.gov/wp-content/uploads/2026/12/Encryption-Statement.pdf),
  because AI companies had disclosed discoveries that affect some of the cryptography in use. It sees
  no immediate and widespread threat, and does not say which cryptography. A pinned checksum depends
  on no signature at all.
- *Is SHA-256 broken?* Not that anybody has said. NIST sees
  [no need to move from SHA-2 to SHA-3](https://csrc.nist.gov/projects/hash-functions/nist-policy-on-hash-functions).
- *Then why SHA3-256 as well?* It is built on a different design. If one of the two ever falls, the
  other still holds, and nothing has to be checked again in a hurry. The price is a second line to
  copy and, on a Mac, a need for Apple's command line tools.
- *Why not rely on Git and Go?* Each uses one hash only. This repository's Git objects are named by
  SHA-256, not by the usual SHA-1, and `go.sum` has SHA-256 too.

The lists come with the files. They show damage and changes, not that this repository is honest: for
that, read the code or compare with a copy you trust.

## What you accept

- *Garmin's rules.* The Personal API is for personal, non-commercial use. A key lasts a year at most.
  Garmin does not publish its limits, and can change or end the API at any time.
- *Your data leaves Garmin.* Fields with your name, email address, phone number, birth date, profile
  picture or a device's serial number are removed. All the rest goes to your MCP client and the AI
  behind it: health data, places, titles and notes.
- *It is a snapshot.* Nothing updates itself, and changes in the original have to be ported by hand.
  Most of the binary is Go's standard library, so rebuild after each Go patch release.
- *Pins break on purpose.* Every change, a new Go version included, gives another binary, and the
  launcher refuses it until it has both new pins. The launcher needs a server from this repository's
  0.20.0-go.1 or later.
- *The launcher is for macOS.* On Linux the key is in a file, and nothing checks the binary when it
  starts.
- *It does not protect you from yourself.* A program that runs as you can change the pins, the
  launcher or this folder.
- *Stricter than the original.* Oversized answers and unsafe files are refused, and proxy settings are
  ignored. See [docs/differences.md](docs/differences.md).
- *Simple over complete.* The scripts are short enough to read in a few minutes. They do not guard
  against everything: for example, a build that hangs waits for your Ctrl-C.
- *What was tested where.* The tests, the build, the signing and the launcher's `--check` ran on macOS
  27.3.1 with Apple silicon. The tests also ran on Linux: x86-64 with glibc and musl, arm64 with glibc,
  bash 3.2 and 5. Intel Macs and older versions of macOS are untested.
- *Who wrote it.* An AI, Claude, wrote most of the code and tests under the author's direction. Nobody
  has audited it.

## License

Three files are neither MIT nor 0BSD: `fit.go`, `fitprofile_gen.go` and `testdata/exercises.json`. They
follow Garmin's FIT SDK and are under [Garmin's FIT license](third_party/licenses/garmin_fitsdk.LICENSE.txt)
only. It is free of charge but much more restrictive: it limits passing them on and does not allow
sublicensing. The server you build contains the first two, so read that license before you share or sell
either.

You can use, change and sell everything else:

- [MIT](LICENSE) for all that comes from the original, which is most of the server. Keep the copyright
  notice.
- [0BSD](LICENSE-0BSD) for the files that say so in their first lines, such as the shell scripts and
  the checksum tool. No conditions at all.
- The modules in `vendor/` keep their own licenses: MIT, BSD and Apache. Keep their notices too.
  [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) lists them.

These licenses cover the code;
Garmin's terms for its API apply to whoever uses the API.

More: [how to test, regenerate and release](docs/development.md) and
[the rules for the shell scripts](docs/shell-hardening.md).
