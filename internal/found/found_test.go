package found

import "testing"

// A share may spell a folder in the other Unicode form, or another case,
// from the database: it is still the same folder (item 97).
func TestKeyComparesAsAShareDoes(t *testing.T) {
	db := "/media/Movies/Ame\u0301lie (2001)/" // decomposed é, a trailing slash
	disk := `\media\movies\Amélie (2001)`      // composed é, Windows slashes
	if key(db) != key(disk) {
		t.Fatalf("%q and %q read as two folders", key(db), key(disk))
	}
	if key("/media/Movies/Amelie (2001)") == key(disk) {
		t.Fatal("an e is not an é")
	}
}
