package goversion

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	Recommended = "1.26"
	// SecurityFloor is the lowest patch release of the Recommended line with
	// every known standard library vulnerability fixed.
	SecurityFloor = "1.26.10"
	MinimumCLI    = "1.26.10"
)

var (
	versionPattern = regexp.MustCompile(`^1\.([0-9]+)$`)
	releasePattern = regexp.MustCompile(`^(?:go)?1\.([0-9]+)(?:\.([0-9]+))?`)
)

type Support string

const (
	Latest      Support = "latest"
	Unsupported Support = "unsupported"
	Future      Support = "future"
)

func Validate(version string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("version %q must use major.minor format, for example %s", version, Recommended)
	}
	return nil
}

func Classify(version string) Support {
	match := versionPattern.FindStringSubmatch(version)
	if len(match) != 2 {
		return Unsupported
	}
	minor, _ := strconv.Atoi(match[1])
	switch {
	case minor == 26:
		return Latest
	case minor > 26:
		return Future
	default:
		return Unsupported
	}
}

func Description(version string) string {
	switch Classify(version) {
	case Latest:
		return "recommended for new projects; latest supported release line"
	case Future:
		return "newer than this GOKUB release policy; verify your toolchain and dependencies"
	default:
		return "unsupported by Go upstream; plan an upgrade"
	}
}

// GoModVersion returns the version to write to a generated go.mod. The
// Recommended line is raised to SecurityFloor so projects cannot build with an
// older, vulnerable patch release; other lines are written as selected.
func GoModVersion(version string) string {
	if version == Recommended {
		return SecurityFloor
	}
	return version
}

// EffectiveGoMod returns the release a go.mod builds with at minimum: the
// toolchain directive when present, otherwise the go directive. Unlike
// ParseGoMod it keeps the patch component.
func EffectiveGoMod(content string) string {
	var goLine, toolchain string
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "go":
			goLine = fields[1]
		case "toolchain":
			toolchain = strings.TrimPrefix(fields[1], "go")
		}
	}
	if toolchain != "" && !BelowSecurityFloor(toolchain) {
		return toolchain
	}
	return goLine
}

// BelowSecurityFloor reports whether a Go release is older than SecurityFloor.
// Pre-releases and a bare major.minor count as patch zero. Unparseable values
// return false so callers do not warn about versions they cannot compare.
func BelowSecurityFloor(version string) bool {
	minor, patch, ok := parseRelease(version)
	if !ok {
		return false
	}
	floorMinor, floorPatch, _ := parseRelease(SecurityFloor)
	return minor < floorMinor || (minor == floorMinor && patch < floorPatch)
}

func parseRelease(version string) (minor, patch int, ok bool) {
	match := releasePattern.FindStringSubmatch(version)
	if match == nil {
		return 0, 0, false
	}
	minor, _ = strconv.Atoi(match[1])
	if match[2] != "" {
		patch, _ = strconv.Atoi(match[2])
	}
	return minor, patch, true
}

// FloorGuidance returns the upgrade advice for a release below SecurityFloor.
func FloorGuidance(version string) string {
	return fmt.Sprintf("go.mod %s is below security floor %s; run: go get go@%s", version, SecurityFloor, SecurityFloor)
}

func ParseGoMod(content string) string {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "go" {
			// go.mod may pin a patch release (e.g. "go 1.25.7"); GOKUB tracks the
			// major.minor line, so normalize before validating.
			version := MajorMinor(fields[1])
			if Validate(version) == nil {
				return version
			}
		}
	}
	return ""
}

// MajorMinor reduces a Go version to its major.minor form, dropping any patch
// component (1.25.7 -> 1.25).
func MajorMinor(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return version
}
