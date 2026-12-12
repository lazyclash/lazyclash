// Package buildinfo provides the lazyclash client version.
package buildinfo

import (
	"encoding/hex"
	"runtime/debug"
	"strings"
	"sync"
)

const development = "dev"

// Version is the raw version used by upgrades and the TUN installer.
// Release builds inject the full Git tag with -ldflags -X.
var Version = development

func IsDev() bool { return Version == development }

// DisplayVersion adds build provenance only to human-facing development
// versions. Never inspect the repository in the caller's working directory.
func DisplayVersion() string {
	if !IsDev() {
		return Version
	}
	return developmentVersion()
}

var developmentVersion = sync.OnceValue(func() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return development
	}
	return formatDevelopment(info.Settings)
})

func formatDevelopment(settings []debug.BuildSetting) string {
	var vcs, rev, modified string
	for _, s := range settings {
		switch s.Key {
		case "vcs":
			vcs = s.Value
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if vcs != "git" || (len(rev) != 40 && len(rev) != 64) {
		return development
	}
	if _, err := hex.DecodeString(rev); err != nil {
		return development
	}
	short := strings.ToLower(rev[:8])
	if modified == "true" {
		short += "-dirty"
	}
	return development + " (" + short + ")"
}
