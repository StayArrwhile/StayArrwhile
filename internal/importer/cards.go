package importer

// The "Needs you" cards the placing step of an import raises: the name is
// another title's file (item 150's neighbour), the file couldn't be
// placed, the old one couldn't be moved aside.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// nameTaken is the "Needs you" card for a file that would land on a
// library file another film, episode or track holds (item 150's
// neighbour). A renumbered episode keeps its file under its old name, and
// the episode now on that number can be named the same (a pattern without
// the title, or renaming off): commit would recycle the other's file, and
// the record would take it from its episode. Nothing at dest, a file no
// title holds, or one this import replaces (replaces says which) goes
// ahead as before. who names the holder in the card; hint is the way out.
func (im *Importer) nameTaken(ctx context.Context, dest string, replaces func(fileID int64) bool, who func(dbgen.MediaFile) string, hint string) *Blocked {
	if _, err := os.Lstat(dest); err != nil {
		return nil // nothing there
	}
	mf, err := im.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(dest))
	if err != nil || replaces(mf.ID) {
		return nil // a file no title knows, or this import's to replace
	}
	n, err := im.DB.Q.CountFileHolders(ctx, &mf.ID)
	if err != nil {
		return transferBlocked(fmt.Errorf("check who holds %s: %w", filepath.Base(dest), err))
	}
	if n == 0 {
		return nil
	}
	holder := "another title"
	if who != nil {
		if w := who(mf); w != "" {
			holder = w
		}
	}
	im.Log.Warn("import would land on a file another title holds; held for a person", "dest", filepath.ToSlash(dest), "file_id", mf.ID, "holder", holder)
	return &Blocked{Code: "name_taken", Title: "Import paused: that file name is taken",
		Detail: fmt.Sprintf("%s is already the library's file for %s, and importing this download would replace it. %s",
			filepath.Base(dest), holder, hint),
		Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "remove", Label: "Remove download"}}}
}

// episodesOf names the episodes a library file holds, for nameTaken's card:
// "S01E03 (The Lamp Room)".
func (im *Importer) episodesOf(ctx context.Context) func(dbgen.MediaFile) string {
	return func(mf dbgen.MediaFile) string {
		eps, _ := im.DB.Q.ListEpisodesByFile(ctx, &mf.ID)
		names := make([]string, 0, len(eps))
		for _, e := range eps {
			names = append(names, fmt.Sprintf("S%02dE%02d (%s)", e.SeasonNumber, e.EpisodeNumber, e.Title))
		}
		return strings.Join(names, ", ")
	}
}

// seriesNameHint is nameTaken's way out for an episode: the renumbered
// file taking its new name (RenameRenumbered), which frees this one.
func seriesNameHint(mm settings.MediaManagement) string {
	why := "TMDB may have renumbered the season, and that episode's file still has its old name. "
	if !mm.RenameEpisodes {
		return why + "Turn on Rename imported episodes in Settings · Files and naming: a series refresh then gives that file its new name, " +
			"once TMDB's new numbers have held for half a day. Then try again."
	}
	return why + "A series refresh gives it its new name once TMDB's new numbers have held for half a day (System says what's in the way if it can't). " +
		"Refresh the series then, and try again."
}

// transferBlocked is the "Needs you" card for a file that couldn't be put
// into the library.
func transferBlocked(err error) *Blocked {
	if errors.Is(err, errVanished) {
		return &Blocked{Code: "transfer_failed", Title: "The file disappeared during the import",
			Detail:  "The file disappeared from the download folder while it was being imported. The client may have removed it: a share limit set to remove torrents does this.",
			Choices: []Choice{{Action: "blocklist_search", Label: "Remove and search again", Primary: true}, {Action: "remove", Label: "Remove download"}}}
	}
	return &Blocked{Code: "transfer_failed", Title: "Import failed: couldn't place the file", Detail: err.Error(),
		Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "blocklist_search", Label: "Block and search again"}}}
}

// recycleBlocked is the "Needs you" card for an old file that couldn't be
// moved aside. bin is false when the failure wasn't the recycle bin's.
func recycleBlocked(p string, err error, bin bool) *Blocked {
	b := &Blocked{Code: "recycle_failed", Title: "Import paused: couldn't move the old file aside",
		Detail: fmt.Sprintf("StayArrwhile never overwrites files, and moving %s to the recycle bin failed: %v.", filepath.Base(p), err),
		Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "settings", Label: "Change the recycle bin", Href: "/settings/media#recycle-bin"},
			{Action: "replace_delete", Label: "Replace without keeping the old file", Confirm: "This deletes the old file for good: it won't go to the recycle bin."}}}
	if !bin {
		b.Detail = fmt.Sprintf("StayArrwhile never overwrites files, and moving %s aside failed: %v.", filepath.Base(p), err)
	}
	return b
}
