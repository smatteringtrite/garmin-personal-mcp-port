# Testing, regenerating and releasing

Everything here works on macOS and Linux. Only the steps that say so need a network.

## Tests

- `go test ./...` has everything: unit tests, the original's answers for 48 synthetic .FIT files
  (`testdata/`, no real data), the limits, and the shell scripts (`scripts_test.go`, with stand-ins for
  the Keychain and code signing). `-short` leaves out a full run of `build.sh`.
- `go test -run '^$' -fuzz FuzzFit -fuzztime 5m` looks for crashes in the .FIT decoder. There are four
  more fuzz targets in `robust_test.go`.

## Comparing with the original

`tools/parity/run.sh` runs the original and the port against a fake Garmin server and fails if any
answer or request differs. This and the generated files need four npm packages. Get them once, with a
network:

```sh
mkdir -p tools/parity/node_modules && cd tools/parity/node_modules
npm pack @indaco/garmin-personal-mcp@0.20.0 @garmin/fitsdk@21.223.0 @garmin/fitsdk@21.225.0 fflate@0.8.4
go run ../../sums *.tgz | diff ../packages.sums - && echo OK
```

Go on only if this ends with `OK`: the packages then have both checksums that `packages.sums` lists.

```sh
mkdir -p original @garmin/fitsdk fitsdk-new fflate
tar -xzf indaco-garmin-personal-mcp-0.20.0.tgz -C original --strip-components 1
tar -xzf garmin-fitsdk-21.223.0.tgz -C @garmin/fitsdk --strip-components 1
tar -xzf garmin-fitsdk-21.225.0.tgz -C fitsdk-new --strip-components 1
tar -xzf fflate-0.8.4.tgz -C fflate --strip-components 1
cd ../../..
tools/parity/run.sh
```

A good result ends with `OK: no difference`. The comparison makes its .FIT files with the SDK version that
the original has inside, because the port knows more exercise names.

## Generated files

With the packages from above:

- `fitprofile_gen.go`: `node tools/genprofile/gen.mjs tools/parity/node_modules/fitsdk-new | gofmt > fitprofile_gen.go`
- `defs/*.json`: `node tools/gendefs/gen.mjs "$PWD/tools/parity/node_modules/original" defs`

To change a dependency: edit `go.mod`, run `go mod tidy` and `go mod vendor` (needs a network), read the
diff, test.

## Release

1. Raise `portVersion` in `main.go` and run the tests.
2. `go run ./tools/sums -write` writes `SHA256SUMS` and `SHA3-256SUMS`. Do this last, and commit the lists
   with the change.

## The shell scripts

They follow [shell-hardening.md](shell-hardening.md), but stay short. Where the two clash, short wins, on
purpose: they have no version of their own (the lists identify them), no locks, no time limits for the
steps of a build, and a table of cases instead of fuzzers and planted faults.
