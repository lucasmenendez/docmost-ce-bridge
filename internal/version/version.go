// Package version exposes the build version and commit.
package version

// Values are overridden at build time with -ldflags.
var (
	Version = "dev"
	Commit  = "unknown"
)

// Info describes the running build.
type Info struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Get returns the current build information.
func Get() Info {
	return Info{
		Name:    "docmost-bridge",
		Version: Version,
		Commit:  Commit,
	}
}
