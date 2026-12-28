package version

var (
	Version = "0.6.1"
	Commit  = "dev"
)

type Info struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

func Current() Info {
	return Info{Name: "ci-kit", Version: Version, Commit: Commit}
}
