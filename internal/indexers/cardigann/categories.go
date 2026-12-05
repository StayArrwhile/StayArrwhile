package cardigann

import "strings"

// Standard Newznab categories, by the names definitions use in
// caps.categorymappings ("Movies/HD", "TV/Anime", …).
var standardCats = map[string]int{
	"Console": 1000, "Console/NDS": 1010, "Console/PSP": 1020, "Console/Wii": 1030, "Console/XBox": 1040,
	"Console/XBox 360": 1050, "Console/Wiiware": 1060, "Console/XBox 360 DLC": 1070, "Console/PS3": 1080,
	"Console/Other": 1090, "Console/3DS": 1110, "Console/PS Vita": 1120, "Console/WiiU": 1130, "Console/XBox One": 1140,
	"Console/PS4": 1180,
	"Movies":      2000, "Movies/Foreign": 2010, "Movies/Other": 2020, "Movies/SD": 2030, "Movies/HD": 2040,
	"Movies/UHD": 2045, "Movies/BluRay": 2050, "Movies/3D": 2060, "Movies/DVD": 2070, "Movies/WEB-DL": 2080, "Movies/x265": 2090,
	"Audio": 3000, "Audio/MP3": 3010, "Audio/Video": 3020, "Audio/Audiobook": 3030, "Audio/Lossless": 3040,
	"Audio/Other": 3050, "Audio/Foreign": 3060,
	"PC": 4000, "PC/0day": 4010, "PC/ISO": 4020, "PC/Mac": 4030, "PC/Mobile-Other": 4040, "PC/Games": 4050,
	"PC/Mobile-iOS": 4060, "PC/Mobile-Android": 4070,
	"TV": 5000, "TV/WEB-DL": 5010, "TV/Foreign": 5020, "TV/SD": 5030, "TV/HD": 5040, "TV/UHD": 5045, "TV/Other": 5050,
	"TV/Sport": 5060, "TV/Anime": 5070, "TV/Documentary": 5080, "TV/x265": 5090,
	"XXX":   6000,
	"Books": 7000, "Books/Mags": 7010, "Books/EBook": 7020, "Books/Comics": 7030, "Books/Technical": 7040,
	"Books/Other": 7050, "Books/Foreign": 7060,
	"Other": 8000, "Other/Misc": 8010, "Other/Hashed": 8020,
}

var catNames = func() map[int]string {
	m := make(map[int]string, len(standardCats))
	for k, v := range standardCats {
		m[v] = k
	}
	return m
}()

// CategoryID returns the Newznab id for a standard name (case-insensitive).
func CategoryID(name string) (int, bool) {
	if id, ok := standardCats[name]; ok {
		return id, true
	}
	for k, v := range standardCats {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return 0, false
}

// CategoryName returns a standard category's name.
func CategoryName(id int) string { return catNames[id] }

// parentCat is the top-level category of id (2040 → 2000).
func parentCat(id int) int { return id / 1000 * 1000 }
