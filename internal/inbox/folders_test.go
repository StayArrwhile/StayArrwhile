package inbox

// The folders a filing makes are checked to be inside the music root the
// same way the plan checks it: a music root that is a volume's root, or
// (on Windows) a root spelt in another case, is inside.

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMakeFoldersAgreesWithThePlansCheck(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Artist", "Album (2022)")
	roots := map[string]string{"the volume's root": filepath.VolumeName(dir) + string(filepath.Separator)}
	if runtime.GOOS == "windows" {
		tmp := filepath.Dir(filepath.Dir(dir))
		roots["the root in another case"] = strings.ToUpper(tmp)
		if strings.ToUpper(tmp) == tmp {
			roots["the root in another case"] = strings.ToLower(tmp)
		}
	}
	s := &Service{}
	for name, root := range roots {
		var j Journal
		err := s.makeFolders(root, dir, &j)
		t.Logf("%s: root %q, folder %q: the plan's check says inside=%v; makeFolders says %v", name, root, dir, inside(root, dir), err)
		if inside(root, dir) && err != nil {
			t.Errorf("%s: the plan lets it through, and filing then refuses it: %v", name, err)
		}
	}
}

// A folder outside the music root, or the root itself, is never made.
func TestMakeFoldersRefusesWhatIsntBelowTheRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "music")
	s := &Service{}
	for _, dir := range []string{filepath.Join(base, "elsewhere", "Album"), filepath.Join(root, "..", "music2", "Album"), root} {
		var j Journal
		if err := s.makeFolders(root, dir, &j); err == nil || len(j.MadeFolders) != 0 {
			t.Errorf("%s: made %v (%v)", dir, j.MadeFolders, err)
		}
	}
}
