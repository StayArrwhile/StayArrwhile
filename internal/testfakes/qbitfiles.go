package testfakes

// Where the qBittorrent fake's torrents keep their files, laid out as the
// real one does (TorrentImpl at release-5.0.0; strict fakes, F35 stage 2).

import (
	"os"
	"path/filepath"
)

// multiFile reports whether a torrent has a root folder of its own.
func multiFile(files []TorrentFile) bool {
	for _, f := range files {
		if f.Path != "" {
			return true
		}
	}
	return false
}

// root is a torrent's content path on this machine, as
// TorrentImpl::contentPath gives it (qBittorrent release-5.0.0): a torrent
// with one file reports that file, even in a folder (Name/Name.mkv, D-4's
// leftover: the fake reported the folder, kinder than the real thing);
// with more, its root folder, or with none (a flat torrent) the storage
// location itself.
func (j *job) root() string {
	switch {
	case len(j.files) == 1 && j.files[0].Path == "":
		return filepath.Join(j.dir, j.name) // a single-file torrent: name is the file
	case len(j.files) == 1 && j.flat:
		return filepath.Join(j.dir, filepath.FromSlash(j.files[0].Path))
	case len(j.files) == 1:
		return filepath.Join(j.dir, j.name, filepath.FromSlash(j.files[0].Path))
	case j.flat:
		return j.dir
	}
	return filepath.Join(j.dir, j.name)
}

// removeFiles deletes a torrent's files as "Remove with its files" does:
// its folder, or a flat torrent's files one by one.
func (j *job) removeFiles() {
	if j.flat {
		for _, f := range j.files {
			_ = os.Remove(filepath.Join(j.dir, filepath.FromSlash(f.Path)))
		}
		return
	}
	_ = os.RemoveAll(filepath.Join(j.dir, j.name))
}

// writeTorrent writes a torrent's files under dir/name, or straight into
// dir when flat (no lock needed).
func writeTorrent(dir, name string, flat bool, files []TorrentFile, content func(name, path string) []byte) {
	for _, f := range files {
		p := filepath.Join(dir, name)
		switch {
		case f.Path != "" && flat:
			p = filepath.Join(dir, filepath.FromSlash(f.Path))
		case f.Path != "":
			p = filepath.Join(dir, name, filepath.FromSlash(f.Path))
		}
		if content != nil {
			if b := content(name, f.Path); b != nil {
				writeContent(p, b)
				continue
			}
		}
		writeFile(p, f.Size)
	}
}
