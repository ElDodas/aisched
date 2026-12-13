package buildinfo

import "fmt"

// These defaults are used by builds without linker flags.
var (
	commit    = "dev"
	buildDate = "dev"
	tree      = "unknown"
)

type Info struct {
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	Tree      string `json:"tree"`
}

func Current() Info {
	return Info{Commit: commit, BuildDate: buildDate, Tree: tree}
}

func (i Info) String() string {
	return fmt.Sprintf("commit=%s build_date=%s tree=%s", i.Commit, i.BuildDate, i.Tree)
}
