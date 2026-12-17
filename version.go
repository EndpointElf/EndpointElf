package EndpointElf

import (
	"runtime/debug"
)

var (
	GitTag string
)

func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}

	// Return whatever Git has first
	if GitTag != "" {
		return GitTag
	}

	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			if len(setting.Value) >= 8 {
				return "dev-" + setting.Value[:8]
			}
		}
	}

	return "v0.0.0"
}
