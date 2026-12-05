package app

import (
	"os"
	"path/filepath"
)

// definitionsFolder is the name of the folder of indexer definitions that
// ships beside the program: Prowlarr/Indexers' snapshot, under its own
// licence (GPL-2.0, by way of Jackett), kept out of the program's own code.
const definitionsFolder = "indexer-definitions"

// indexerDefinitions is where the shipped indexer definitions are: the
// folder set (STAYARR_INDEXER_DEFINITIONS; the Docker image sets it), else
// indexer-definitions next to the program, else in the working folder (a
// checkout: development, the tests, the browser tests). When none is there,
// the working folder's is named, and Settings · Indexers and the log say
// it's missing, in plain words.
func indexerDefinitions(set string) string {
	if set != "" {
		return set
	}
	if exe, err := os.Executable(); err == nil {
		if dir := filepath.Join(filepath.Dir(exe), definitionsFolder); isDir(dir) {
			return dir
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return filepath.Join(wd, definitionsFolder)
	}
	return definitionsFolder
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
