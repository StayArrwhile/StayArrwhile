package mediaserver

// refreshOn says which events change files a server should rescan: an
// import, an upgrade, and library files renamed in place (episodes TMDB
// renumbered, importer.EventRenamed).
func refreshOn(event string) bool {
	switch event {
	case "import.done", "upgrade.done", "files.renamed":
		return true
	}
	return false
}
