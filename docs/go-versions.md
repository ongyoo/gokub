# Go Version Policy

GOKUB keeps the CLI toolchain and generated-project toolchain separate.

| Use | Version | Guidance |
|---|---:|---|
| New projects | Go 1.26 | Recommended default; generated `go.mod` pins Go 1.26.11 |
| GOKUB CLI source | Go 1.26.11+ | Minimum version used to build the CLI itself |
| Go 1.25 and older | Team-defined | Lacks current security fixes; use temporarily while planning an upgrade |

Go 1.26.11 is the security floor: older releases carry known standard library
vulnerabilities, including GO-2026-6809 in `crypto/x509` and GO-2026-6859 in `net/http`.

For teams carrying older services, Go 1.25 and earlier are legacy baselines.
GOKUB accepts them as custom values and reports upgrade guidance instead of
blocking generation.

The Go project supports each major release until two newer major releases are
available. GOKUB's built-in policy is a release-time snapshot of the official
[Go release history and support policy](https://go.dev/doc/devel/release), not a
network lookup performed whenever the CLI runs.

## Select A Version

The interactive wizard offers Go 1.26 and a custom value. For automation:

```bash
gokub new example-api --go-version 1.26
gokub new legacy-api --go-version 1.24
```

Use `major.minor` format. Do not include `go`, a patch version, or a toolchain
suffix. GOKUB writes the selected value to all version-sensitive generated files,
and raises `go.mod` to Go 1.26.11 when Go 1.26 is selected:

- `.gokub.yaml`
- `go.mod`
- `Dockerfile`
- `.github/workflows/ci.yml`

Run `gokub status` to see the selected version and lifecycle guidance. Run
`gokub doctor` to detect drift between `.gokub.yaml` and `go.mod`. Both warn when
`go.mod` is below the security floor, without failing the check. Generated CI
also runs `govulncheck`, so vulnerabilities disclosed after generation fail the build.

## Choosing A Baseline

Choose Go 1.26 for a new service unless deployment infrastructure or an approved
organization toolchain requires otherwise. A custom older version is useful for
migration work, but verify that every pinned dependency still supports that
toolchain.

`gokub upgrade` preserves the version found in an existing `go.mod`; it does not
silently move an older project to the recommended release. Change the version
explicitly when the project and CI are ready.
