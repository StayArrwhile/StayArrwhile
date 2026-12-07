// Command fixturegen writes the importer's contract fixtures:
// testdata/migrate/<app>/<version>/*.json, the API responses of each
// supported *arr version, in the shapes the Servarr OpenAPI documents
// (Radarr v3–v5, Sonarr v3–v4, Lidarr v1–v2, Prowlarr v1) and Bazarr's and
// Seerr's own APIs.
//
// The "primary" versions hold the design fixture (docs/design/fixtures.md): the
// stack on 192.0.2.20 with 412 films, 86 series, 57 artists, 5 indexers,
// 23 custom formats, 3 users and 41 requests. The others are small
// libraries that exercise each version's differences.
//
// Every title and person is invented. Output is deterministic.
//
//	go run ./internal/migrate/fixturegen
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var root = filepath.Join("testdata", "migrate")

func main() {
	// Only the app folders are generated; plans/ holds the test snapshots.
	for _, app := range []string{"radarr", "sonarr", "lidarr", "prowlarr", "bazarr", "seerr"} {
		if err := os.RemoveAll(filepath.Join(root, app)); err != nil {
			fail(err)
		}
	}
	primary()
	older()
	fmt.Println("wrote", root)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func write(dir, name string, v any) {
	p := filepath.Join(root, dir, filepath.FromSlash(name)+".json")
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		fail(err)
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(p, append(b, '\n'), 0o600); err != nil {
		fail(err)
	}
}

type obj = map[string]any

// --- qualities ---

type q struct {
	id         int
	name       string
	source     string
	resolution int
	modifier   string
}

// Radarr's catalogue (ids match StayArrwhile's).
var radarrQ = []q{
	{0, "Unknown", "unknown", 0, "none"}, {24, "WORKPRINT", "workprint", 0, "none"}, {25, "CAM", "cam", 0, "none"},
	{26, "TELESYNC", "telesync", 0, "none"}, {27, "TELECINE", "telecine", 0, "none"}, {29, "REGIONAL", "dvd", 480, "regional"},
	{28, "DVDSCR", "dvd", 480, "screener"}, {1, "SDTV", "tv", 480, "none"}, {2, "DVD", "dvd", 0, "none"}, {23, "DVD-R", "dvd", 480, "remux"},
	{8, "WEBDL-480p", "webdl", 480, "none"}, {12, "WEBRip-480p", "webrip", 480, "none"}, {20, "Bluray-480p", "bluray", 480, "none"},
	{21, "Bluray-576p", "bluray", 576, "none"}, {4, "HDTV-720p", "tv", 720, "none"}, {5, "WEBDL-720p", "webdl", 720, "none"},
	{14, "WEBRip-720p", "webrip", 720, "none"}, {6, "Bluray-720p", "bluray", 720, "none"}, {9, "HDTV-1080p", "tv", 1080, "none"},
	{3, "WEBDL-1080p", "webdl", 1080, "none"}, {15, "WEBRip-1080p", "webrip", 1080, "none"}, {7, "Bluray-1080p", "bluray", 1080, "none"},
	{30, "Remux-1080p", "bluray", 1080, "remux"}, {16, "HDTV-2160p", "tv", 2160, "none"}, {18, "WEBDL-2160p", "webdl", 2160, "none"},
	{17, "WEBRip-2160p", "webrip", 2160, "none"}, {19, "Bluray-2160p", "bluray", 2160, "none"}, {31, "Remux-2160p", "bluray", 2160, "remux"},
	{22, "BR-DISK", "bluray", 1080, "brdisk"}, {10, "Raw-HD", "tv", 1080, "rawhd"},
}

// Sonarr's catalogue (its own ids and names).
var sonarrQ = []q{
	{0, "Unknown", "unknown", 0, ""}, {1, "SDTV", "television", 480, ""}, {12, "WEBRip-480p", "webRip", 480, ""},
	{8, "WEBDL-480p", "web", 480, ""}, {2, "DVD", "dvd", 480, ""}, {13, "Bluray-480p", "bluray", 480, ""},
	{22, "Bluray-576p", "bluray", 576, ""}, {4, "HDTV-720p", "television", 720, ""}, {14, "WEBRip-720p", "webRip", 720, ""},
	{5, "WEBDL-720p", "web", 720, ""}, {6, "Bluray-720p", "bluray", 720, ""}, {9, "HDTV-1080p", "television", 1080, ""},
	{15, "WEBRip-1080p", "webRip", 1080, ""}, {3, "WEBDL-1080p", "web", 1080, ""}, {7, "Bluray-1080p", "bluray", 1080, ""},
	{20, "Bluray-1080p Remux", "blurayRaw", 1080, ""}, {16, "HDTV-2160p", "television", 2160, ""}, {17, "WEBRip-2160p", "webRip", 2160, ""},
	{18, "WEBDL-2160p", "web", 2160, ""}, {19, "Bluray-2160p", "bluray", 2160, ""}, {21, "Bluray-2160p Remux", "blurayRaw", 2160, ""},
	{10, "Raw-HD", "televisionRaw", 1080, ""},
}

func qjson(x q, sonarr bool) obj {
	o := obj{"id": x.id, "name": x.name, "source": x.source, "resolution": x.resolution}
	if !sonarr {
		o["modifier"] = x.modifier
	}
	return o
}

func find(list []q, name string) q {
	for _, x := range list {
		if x.name == name {
			return x
		}
	}
	panic("no quality " + name)
}

// ladder builds a profile's items. groups put WEB-DL and WEBRip together
// per resolution, as both apps do by default; allowed lists names (group
// names count) that are switched on.
func ladder(list []q, sonarr bool, allowed ...string) []obj {
	on := map[string]bool{}
	for _, a := range allowed {
		on[a] = true
	}
	groups := map[string][2]string{
		"WEB 480p": {"WEBDL-480p", "WEBRip-480p"}, "WEB 720p": {"WEBDL-720p", "WEBRip-720p"},
		"WEB 1080p": {"WEBDL-1080p", "WEBRip-1080p"}, "WEB 2160p": {"WEBDL-2160p", "WEBRip-2160p"},
	}
	inGroup := map[string]string{}
	for g, m := range groups {
		inGroup[m[0]], inGroup[m[1]] = g, g
	}
	gid := map[string]int{"WEB 480p": 1000, "WEB 720p": 1001, "WEB 1080p": 1002, "WEB 2160p": 1003}
	var items []obj
	done := map[string]bool{}
	for _, x := range list {
		if g, ok := inGroup[x.name]; ok {
			if done[g] {
				continue
			}
			done[g] = true
			var sub []obj
			for _, n := range groups[g] {
				sub = append(sub, obj{"quality": qjson(find(list, n), sonarr), "items": []obj{}, "allowed": on[g]})
			}
			items = append(items, obj{"id": gid[g], "name": g, "items": sub, "allowed": on[g]})
			continue
		}
		items = append(items, obj{"quality": qjson(x, sonarr), "items": []obj{}, "allowed": on[x.name]})
	}
	return items
}

// --- custom formats (TRaSH-style; names shared between the apps) ---

var formatNames = []struct {
	name, re string
	score    int
}{
	{"BR-DISK", `^(?!.*\b((?<!HD[._ -]|HD)DVD|BDRip|720p|MKV|XviD|WMV|d3g|(BD)?REMUX|^(?=.*1080p)(?=.*HEVC)|[xh][-_. ]?26[45]|German.*[DM]L|((?<=\d{4}).*German.*([DM]L)?)(?=.*\b(AVC|HEVC|VC[-_. ]?1|MVC|MPEG[-_. ]?2)\b))\b)(((?=.*\b(Blu[-_. ]?ray|BD|HD[-_. ]?DVD)\b)(?=.*\b(AVC|HEVC|VC[-_. ]?1|MVC|MPEG[-_. ]?2|BDMV|ISO)\b))|^((?=.*\b(((?=.*\b((.*_)?COMPLETE.*|Dis[ck])\b)(?=.*(Blu[-_. ]?ray|HD[-_. ]?DVD)))|3D[-_. ]?BD|BR[-_. ]?DISK|Full[-_. ]?Blu[-_. ]?ray|^((?=.*((BD|UHD)[-_. ]?(25|50|66|100|ISO)))))))).*`, -10000},
	{"LQ", `\b(BiTOR|BEN[-_. ]THE[-_. ]MEN|aXXo|Pahe)\b`, -10000},
	{"x265 (HD)", `[xh][ ._-]?265|\bHEVC(\b|\d)`, -10000},
	{"3D", `\b(3D|SBS|half[ .-]ou|half[ .-]sbs)\b`, -10000},
	{"Upscaled", `\b(Upscaled?|UPS|AI[-_. ]?enhanced)\b`, -10000},
	{"Repack/Proper", `\b(repack|proper)\b`, 5},
	{"Repack2", `\b(repack2)\b`, 6},
	{"HD Bluray Tier 01", `^(CtrlHD|DON|EbP|NCmt|playHD|TayTO|ZQ)$`, 1800},
	{"HD Bluray Tier 02", `^(BBQ|BMF|c0kE|Chotab|CRiSC|CtrlHD)$`, 1750},
	{"WEB Tier 01", `^(ABBIE|AJP69|APEX|PAXA|PEPE|BLUTONiUM|CMRG|CRFW)$`, 1700},
	{"WEB Tier 02", `^(BYNDR|GNOME|KHN|NTb|NOSiViD|TEPES|TOMMY)$`, 1650},
	{"WEB Tier 03", `^(SiGMA|TEPES|ROCCaT|Kitsune|NTG)$`, 1600},
	{"AMZN", `\b(amzn|amazon)\b`, 0},
	{"ATVP", `\b(atvp|aptv|Apple TV\+)\b`, 0},
	{"DSNP", `\b(dsnp|dsny|disney|Disney\+)\b`, 0},
	{"HMAX", `\b(hmax|hbom|hbo[ ._-]?max)\b`, 0},
	{"NF", `\b(nf|netflix(u?hd)?)\b`, 0},
	{"Hybrid", `\bhybrid(\b|\d)`, 100},
	{"Remaster", `Remaster`, 25},
	{"IMAX", `\bIMAX\b`, 800},
	{"Bad Dual Groups", `^(alfaHD|BAT|BlackBit|BNd|C\.A\.A|Cory)$`, -10000},
	{"No-RlsGroup", `^(?!.*(-HDO|-SPARKS|-HONE|-POST)).*$`, -10000},
	{"Obfuscated", `(-Obfuscated|-ROBOT)\b`, -10000},
}

func formats(sonarrSubset bool) []obj {
	var out []obj
	for i, f := range formatNames {
		if sonarrSubset && i%2 == 1 {
			continue
		}
		impl := "ReleaseTitleSpecification"
		if strings.HasPrefix(f.name, "HD Bluray") || strings.HasPrefix(f.name, "WEB Tier") || f.name == "Bad Dual Groups" {
			impl = "ReleaseGroupSpecification"
		}
		out = append(out, obj{
			"id": i + 1, "name": f.name, "includeCustomFormatWhenRenaming": false,
			"specifications": []obj{{
				"name": f.name, "implementation": impl, "implementationName": strings.TrimSuffix(impl, "Specification"),
				"negate": false, "required": false,
				"fields": []obj{{"order": 0, "name": "value", "label": "Regular Expression", "value": f.re, "type": "textbox", "advanced": false, "privacy": "normal"}},
			}},
		})
	}
	return out
}

func formatItems(list []obj) []obj {
	scores := map[string]int{}
	for _, f := range formatNames {
		scores[f.name] = f.score
	}
	var out []obj
	for _, f := range list {
		out = append(out, obj{"format": f["id"], "name": f["name"], "score": scores[f["name"].(string)]})
	}
	return out
}

// --- shared bits ---

func status(app, version string) obj {
	return obj{
		"appName": app, "instanceName": app, "version": version, "buildTime": "2026-09-14T08:12:44Z", "isDebug": false,
		"isProduction": true, "isAdmin": false, "isUserInteractive": false, "startupPath": "/app/bin", "appData": "/config",
		"osName": "ubuntu", "osVersion": "24.04", "isNetCore": true, "isLinux": true, "isOsx": false, "isWindows": false,
		"isDocker": true, "mode": "console", "branch": "main", "authentication": "forms", "databaseType": "sqLite",
		"migrationVersion": 220, "urlBase": "", "runtimeVersion": "8.0.10", "runtimeName": ".NET",
		"startTime": "2026-11-18T07:00:00Z", "packageVersion": version, "packageAuthor": "hotio", "packageUpdateMechanism": "docker",
	}
}

func field(name string, value any, privacy string) obj {
	return obj{"order": 0, "name": name, "label": name, "value": value, "type": "textbox", "advanced": false, "privacy": privacy}
}

// secretValue is what a current build returns for a password or key, or
// the value itself on an old build.
func secretValue(masked bool, v string) string {
	if masked {
		return "********"
	}
	return v
}

func downloadClients(masked bool, catField, cat string) []obj {
	return []obj{
		{"id": 1, "name": "qBittorrent", "implementation": "QBittorrent", "implementationName": "qBittorrent", "configContract": "QBittorrentSettings",
			"enable": true, "protocol": "torrent", "priority": 1, "removeCompletedDownloads": true, "removeFailedDownloads": true, "tags": []int{},
			"fields": []obj{field("host", "192.0.2.20", "normal"), field("port", 8080, "normal"), field("useSsl", false, "normal"),
				field("urlBase", "", "normal"), field("username", "harbour", "userName"), field("password", secretValue(masked, "qbit-fixture-password-4417"), "password"),
				field(catField, cat, "normal")}},
		{"id": 2, "name": "SABnzbd", "implementation": "Sabnzbd", "implementationName": "SABnzbd", "configContract": "SabnzbdSettings",
			"enable": true, "protocol": "usenet", "priority": 1, "removeCompletedDownloads": true, "removeFailedDownloads": true, "tags": []int{},
			"fields": []obj{field("host", "192.0.2.20", "normal"), field("port", 8085, "normal"), field("useSsl", false, "normal"),
				field("urlBase", "", "normal"), field("apiKey", secretValue(masked, "sabfixturekey00000000000000000a1"), "apiKey"),
				field("username", "", "userName"), field("password", secretValue(masked, ""), "password"), field(catField, cat, "normal")}},
	}
}

func remotePaths() []obj {
	return []obj{{"id": 1, "host": "192.0.2.20", "remotePath": "/downloads/", "localPath": "/media/downloads/"}}
}

// Prowlarr's synced copies of its indexers, as they appear in each app.
func syncedIndexers(cat []int) []obj {
	var out []obj
	for i, n := range []string{"Harbour", "Gull", "Lighthouse", "Breakwater", "Pier"} {
		impl, proto := "Newznab", "usenet"
		if i >= 2 {
			impl, proto = "Torznab", "torrent"
		}
		out = append(out, obj{"id": i + 1, "name": n + " (Prowlarr)", "implementation": impl, "implementationName": impl, "protocol": proto,
			"enableRss": i != 4, "enableAutomaticSearch": i != 4, "enableInteractiveSearch": i != 4, "priority": 25, "tags": []int{},
			"fields": []obj{field("baseUrl", fmt.Sprintf("http://192.0.2.20:9696/%d/", i+1), "normal"), field("apiPath", "/api", "normal"),
				field("apiKey", "********", "apiKey"), field("categories", cat, "normal")}})
	}
	return out
}

func delayProfiles() []obj {
	return []obj{{"id": 1, "enableUsenet": true, "enableTorrent": true, "preferredProtocol": "usenet", "usenetDelay": 0, "torrentDelay": 60,
		"bypassIfHighestQuality": true, "bypassIfAboveCustomFormatScore": false, "minimumCustomFormatScore": 0, "order": 2147483647, "tags": []int{}}}
}

func radarrDefinitions() []obj {
	var out []obj
	for i, x := range radarrQ {
		min, max := 0.0, 400.0
		if x.resolution >= 1080 {
			min, max = 15, 1000
		}
		out = append(out, obj{"id": i + 1, "quality": qjson(x, false), "title": x.name, "weight": i + 1, "minSize": min, "maxSize": max, "preferredSize": max * 0.95})
	}
	return out
}

func image(kind, tmdbPath string) obj {
	return obj{"coverType": kind, "url": "/MediaCover/" + kind + ".jpg", "remoteUrl": "https://image.tmdb.org/t/p/original" + tmdbPath}
}

// --- names (all invented) ---

var adjectives = []string{"Amber", "Ashen", "Brass", "Cinder", "Copper", "Drift", "Ember", "Fallow", "Glass", "Gull", "Harbour", "Hollow",
	"Iron", "Juniper", "Lantern", "Low", "Marsh", "Moth", "North", "Pale", "Quiet", "Rook", "Salt", "Shale", "Silver", "Slate", "Tide", "Umber",
	"Velvet", "Winter"}
var nouns = []string{"Anchor", "Bells", "Causeway", "Crossing", "Current", "Dune", "Estuary", "Ferry", "Fog", "Harbour", "Heron", "Inlet",
	"Jetty", "Kestrel", "Lighthouse", "Meridian", "Orchard", "Pier", "Quay", "Reef", "Shoal", "Signal", "Sound", "Spire", "Strand", "Swell",
	"Tern", "Wake", "Weir", "Wharf"}

func genTitles(n, seed int, fixed []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, f := range fixed {
		seen[f] = true
		out = append(out, f)
	}
	for i := 0; len(out) < n; i++ {
		if i > 10*len(adjectives)*len(nouns) {
			panic("not enough invented titles")
		}
		// (i mod 30, i/30) walks every adjective–noun pair once.
		a := adjectives[(i+seed)%len(adjectives)]
		b := nouns[(i/len(adjectives)+i*7+seed*3)%len(nouns)]
		t := a + " " + b
		if i%5 == 3 {
			t = "The " + t
		}
		if a == b || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out[:n]
}

// --- the primary stack (docs/design/fixtures.md) ---

func primary() {
	radarr(radarrOpts{dir: "radarr/v5", version: "5.14.0.9383", films: 412, masked: true, v5: true, primary: true})
	sonarr(sonarrOpts{dir: "sonarr/v4", version: "4.0.11.2680", series: 86, v4: true, masked: true, primary: true})
	lidarr(lidarrOpts{dir: "lidarr/v2", version: "2.7.1.4417", artists: 57, primary: true})
	prowlarr(prowlarrOpts{dir: "prowlarr/v1", version: "1.28.2.4885", masked: true, primary: true})
	bazarr("bazarr/v1", "v1.4.5", 412, 86)
	seerr(seerrOpts{dir: "seerr/v2", version: "2.7.3", title: "Seerr", jellyfin: true, users: 3, requests: 41})
}

func older() {
	radarr(radarrOpts{dir: "radarr/v3", version: "3.2.2.5080", films: 3, v3: true})
	radarr(radarrOpts{dir: "radarr/v4", version: "4.7.5.7809", films: 3, omitFile: true})
	sonarr(sonarrOpts{dir: "sonarr/v3", version: "3.0.10.1567", series: 2})
	lidarr(lidarrOpts{dir: "lidarr/v1", version: "1.4.5.3639", artists: 2})
	prowlarr(prowlarrOpts{dir: "prowlarr/v1-legacy", version: "1.10.5.4116"})
	seerr(seerrOpts{dir: "seerr/overseerr-1", version: "1.33.2", title: "Overseerr", users: 1, requests: 2})
	seerr(seerrOpts{dir: "seerr/jellyseerr-2", version: "2.1.0", title: "Jellyseerr", jellyfin: true, users: 2, requests: 3})
	// The versions the owner runs (shapes checked against their real
	// responses, keys only): Radarr 6, Prowlarr 2, Seerr 3.
	radarr(radarrOpts{dir: "radarr/v6", version: "6.4.4.10685", films: 5, masked: true, v5: true, v6: true})
	prowlarr(prowlarrOpts{dir: "prowlarr/v2", version: "2.7.0.5723", masked: true, v2: true})
	seerr(seerrOpts{dir: "seerr/v3", version: "3.5.2", title: "Seerr", users: 2, requests: 6})
}

type radarrOpts struct {
	dir, version      string
	films             int
	masked, v3, v5    bool
	primary, omitFile bool
	v6                bool
}

// Missing files in the primary set (docs/design/fixtures.md conflicts).
var goneFilms = map[string]int{"Marrowfield": 2019, "Tidewrack": 2021, "Ninth Lantern": 2016}

func radarr(o radarrOpts) {
	d := o.dir
	write(d, "system_status", status("Radarr", o.version))
	write(d, "tag", []obj{{"id": 1, "label": "4k"}, {"id": 2, "label": "kids"}, {"id": 3, "label": "requested"}})
	write(d, "rootfolder", []obj{{"id": 1, "path": "/media/films", "accessible": true, "freeSpace": 1979120929996, "unmappedFolders": []obj{}}})
	cfs := formats(false)
	if !o.primary {
		cfs = cfs[:4]
	}
	write(d, "customformat", cfs)
	profile := func(id int, name string, cutoff int, allowed ...string) obj {
		p := obj{"id": id, "name": name, "upgradeAllowed": true, "cutoff": cutoff, "items": ladder(radarrQ, false, allowed...),
			"minFormatScore": 0, "cutoffFormatScore": 10000, "formatItems": formatItems(cfs),
			"language": obj{"id": -2, "name": "Original"}}
		if !o.v3 {
			p["minUpgradeFormatScore"] = 1
		}
		return p
	}
	profiles := []obj{
		profile(4, "HD-1080p", 7, "HDTV-1080p", "WEB 1080p", "Bluray-1080p"),
		profile(5, "UHD-2160p", 19, "WEB 2160p", "Bluray-2160p", "Remux-2160p"),
		profile(6, "Kids", 1002, "HDTV-720p", "WEB 720p", "Bluray-720p", "HDTV-1080p", "WEB 1080p", "Bluray-1080p"),
	}
	if o.v6 {
		// Same name as Sonarr's HD-1080p, but it also takes Remux-1080p:
		// the clash is suggested "keep separate" with the difference named.
		any := profile(5, "Any", 20, "WORKPRINT", "CAM", "TELESYNC", "SDTV", "DVD", "WEB 480p", "Bluray-480p", "HDTV-720p", "WEB 720p", "Bluray-720p")
		any["upgradeAllowed"] = false
		profiles = []obj{profile(4, "HD-1080p", 7, "HDTV-1080p", "WEB 1080p", "Bluray-1080p", "Remux-1080p"), any}
	}
	write(d, "qualityprofile", profiles)
	write(d, "qualitydefinition", radarrDefinitions())
	write(d, "delayprofile", delayProfiles())
	naming := obj{"id": 1, "renameMovies": true, "replaceIllegalCharacters": true, "colonReplacementFormat": "spaceDash",
		"standardMovieFormat": "{Movie Title} ({Release Year}) [{Quality Full}]", "movieFolderFormat": "{Movie Title} ({Release Year})"}
	if o.v3 {
		naming["colonReplacementFormat"] = 2
	}
	write(d, "config_naming", naming)
	write(d, "downloadclient", downloadClients(o.masked, "movieCategory", "radarr"))
	write(d, "remotepathmapping", remotePaths())
	write(d, "indexer", syncedIndexers([]int{2000, 2010, 2020, 2030, 2040, 2045, 2050, 2060}))

	fixed := []string{"Glass Harbour", "Kestrel", "The Quiet Year", "Northlight", "The Long Static", "Fathom", "Wren", "Copper Moon",
		"Halcyon Road", "Little Thunder", "Kite Season", "Ferryman", "Marrowfield", "Tidewrack", "Ninth Lantern"}
	if !o.primary {
		fixed = []string{"Glass Harbour", "Kestrel", "Northlight"}
	}
	titles := genTitles(o.films, 1, fixed)
	years := map[string]int{"Glass Harbour": 2025, "Kestrel": 2024, "The Quiet Year": 2023, "Northlight": 2024, "Marrowfield": 2019,
		"Tidewrack": 2021, "Ninth Lantern": 2016}
	kids := map[string]bool{"Little Thunder": true, "Kite Season": true}
	var movies []obj
	var onDisk []string
	uhd, kidsN := 0, 0
	for i, t := range titles {
		id := i + 1
		year := 1990 + (i*7)%36
		if y, ok := years[t]; ok {
			year = y
		}
		profile, qual := 4, find(radarrQ, "Bluray-1080p")
		var tags []int
		switch {
		case o.primary && (kids[t] || (kidsN < 12 && i%31 == 17)) && kidsN < 12:
			profile, qual = 6, find(radarrQ, "WEBDL-1080p")
			tags = []int{2}
			kidsN++
		case o.primary && uhd < 82 && i%4 == 2:
			profile, qual = 5, find(radarrQ, "Remux-2160p")
			tags = []int{1}
			uhd++
		case !o.primary && i == 2:
			profile, qual = 5, find(radarrQ, "WEBDL-2160p")
		}
		folder := fmt.Sprintf("%s (%d)", t, year)
		fileName := fmt.Sprintf("%s [%s].mkv", folder, qual.name)
		path := "/media/films/" + folder
		tmdb := 800000 + id*13
		size := int64(8_000_000_000 + (i%17)*700_000_000)
		file := obj{"id": id, "movieId": id, "relativePath": fileName, "path": path + "/" + fileName, "size": size,
			"dateAdded": fmt.Sprintf("2025-%02d-%02dT20:%02d:00Z", 1+i%12, 1+i%28, i%60), "sceneName": "",
			"releaseGroup": []string{"CtrlHD", "NTb", "PAXA", "ZQ"}[i%4], "edition": "",
			"languages": []obj{{"id": 1, "name": "English"}},
			"quality":   obj{"quality": qjson(qual, false), "revision": obj{"version": 1, "real": 0, "isRepack": false}},
			"mediaInfo": obj{"audioChannels": 5.1, "audioCodec": "EAC3", "videoCodec": "x264", "resolution": "1920x1080", "runTime": "1:52:10"}}
		if !o.v3 {
			file["customFormatScore"] = 1800 - (i%3)*100
			file["indexerFlags"] = 0
		}
		m := obj{"id": id, "title": t, "originalTitle": t, "sortTitle": strings.ToLower(strings.TrimPrefix(t, "The ")), "sizeOnDisk": size,
			"status": "released", "overview": "An invented film from the StayArrwhile fixture.", "inCinemas": fmt.Sprintf("%d-03-14T00:00:00Z", year),
			"physicalRelease": fmt.Sprintf("%d-07-01T00:00:00Z", year), "digitalRelease": fmt.Sprintf("%d-06-10T00:00:00Z", year),
			"images":  []obj{image("poster", fmt.Sprintf("/p%07d.jpg", tmdb)), image("fanart", fmt.Sprintf("/b%07d.jpg", tmdb))},
			"website": "", "year": year, "studio": "Pier Hall Pictures", "path": path, "qualityProfileId": profile, "hasFile": true,
			"movieFileId": id, "monitored": true, "minimumAvailability": "released", "isAvailable": true, "folderName": path,
			"runtime": 112, "cleanTitle": strings.ToLower(strings.ReplaceAll(t, " ", "")), "imdbId": fmt.Sprintf("tt9%06d", id), "tmdbId": tmdb,
			"titleSlug": strconv.Itoa(tmdb), "rootFolderPath": "/media/films", "certification": "12A", "genres": []string{"Drama", "Mystery"},
			"tags": nonNil(tags), "added": fmt.Sprintf("2024-%02d-%02dT10:00:00Z", 1+i%12, 1+i%28),
			"ratings":         obj{"tmdb": obj{"votes": 120 + i, "value": 6.5 + float64(i%30)/10, "type": "user"}},
			"alternateTitles": []obj{}, "popularity": 12.5 + float64(i%40),
			"originalLanguage": obj{"id": 1, "name": "English"},
		}
		if o.v3 {
			m["ratings"] = obj{"votes": 120 + i, "value": 6.5 + float64(i%30)/10}
			delete(m, "originalLanguage")
		}
		if o.v6 {
			// Radarr 6 drops the file's format score and adds these.
			delete(file, "customFormatScore")
			file["originalFilePath"] = "Release." + strconv.Itoa(year) + ".mkv"
			file["qualityCutoffNotMet"] = false
			m["collection"] = obj{"title": "", "tmdbId": 0}
			m["keywords"] = []string{}
			m["releaseDate"] = fmt.Sprintf("%d-06-10T00:00:00Z", year)
			m["secondaryYearSourceId"] = 0
			m["ratings"].(obj)["imdb"] = obj{"votes": 900 + i, "value": 7.1, "type": "user"}
		}
		if o.v5 {
			m["statistics"] = obj{"movieFileCount": 1, "sizeOnDisk": size, "releaseGroups": []string{file["releaseGroup"].(string)}}
		}
		if o.omitFile && i == 1 {
			// Some older builds leave movieFile out; the importer asks
			// /moviefile for it.
			write(d, "moviefile/"+strconv.Itoa(id), []obj{file})
		} else {
			m["movieFile"] = file
		}
		movies = append(movies, m)
		if _, gone := goneFilms[t]; !gone {
			onDisk = append(onDisk, file["path"].(string))
		}
	}
	if o.primary {
		by := map[any]int{}
		for _, m := range movies {
			by[m["qualityProfileId"]]++
		}
		// docs/design/fixtures.md and D2Import: 318 HD-1080p, 82 UHD-2160p, 12 Kids.
		if by[4] != 318 || by[5] != 82 || by[6] != 12 {
			fail(fmt.Errorf("profile split is %v, want 318/82/12", by))
		}
	}
	write(d, "movie", movies)
	writeDisk(d, onDisk)
}

// writeDisk lists the files a test should create to stand in for the
// owner's disk (everything except the films whose files are gone).
func writeDisk(dir string, paths []string) {
	sort.Strings(paths)
	p := filepath.Join(root, dir, "disk.txt")
	if err := os.WriteFile(p, []byte(strings.Join(paths, "\n")+"\n"), 0o600); err != nil {
		fail(err)
	}
}

func nonNil(v []int) []int {
	if v == nil {
		return []int{}
	}
	return v
}

type sonarrOpts struct {
	dir, version string
	series       int
	v4, masked   bool
	primary      bool
}

func sonarr(o sonarrOpts) {
	d := o.dir
	write(d, "system_status", status("Sonarr", o.version))
	write(d, "tag", []obj{{"id": 1, "label": "kids"}, {"id": 2, "label": "requested"}})
	write(d, "rootfolder", []obj{{"id": 1, "path": "/media/tv", "accessible": true, "freeSpace": 1979120929996, "totalSpace": 8000000000000, "unmappedFolders": []obj{}}})
	var cfs []obj
	if o.v4 {
		cfs = formats(true)
		write(d, "customformat", cfs)
	} else {
		write(d, "languageprofile", []obj{{"id": 1, "name": "English", "upgradeAllowed": false, "cutoff": obj{"id": 1, "name": "English"},
			"languages": []obj{{"language": obj{"id": 1, "name": "English"}, "allowed": true}}}})
	}
	profile := func(id int, name string, cutoff int, allowed ...string) obj {
		p := obj{"id": id, "name": name, "upgradeAllowed": true, "cutoff": cutoff, "items": ladder(sonarrQ, true, allowed...)}
		if o.v4 {
			p["minFormatScore"], p["cutoffFormatScore"], p["minUpgradeFormatScore"], p["formatItems"] = 0, 10000, 1, formatItems(cfs)
		}
		return p
	}
	write(d, "qualityprofile", []obj{
		profile(1, "HD-1080p", 7, "HDTV-1080p", "WEB 1080p", "Bluray-1080p"),
		profile(2, "Ultra-HD", 19, "WEB 2160p", "Bluray-2160p", "Bluray-2160p Remux"),
	})
	var defs []obj
	for i, x := range sonarrQ {
		defs = append(defs, obj{"id": i + 1, "quality": qjson(x, true), "title": x.name, "weight": i + 1, "minSize": 0, "maxSize": 1000, "preferredSize": 995})
	}
	write(d, "qualitydefinition", defs)
	write(d, "delayprofile", delayProfiles())
	write(d, "config_naming", obj{"id": 1, "renameEpisodes": true, "replaceIllegalCharacters": true, "colonReplacementFormat": 4,
		"multiEpisodeStyle": 5, "standardEpisodeFormat": "{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}]",
		"dailyEpisodeFormat": "{Series Title} - {Air-Date} - {Episode Title} [{Quality Full}]",
		"animeEpisodeFormat": "{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}]",
		"seriesFolderFormat": "{Series Title} ({Series Year})", "seasonFolderFormat": "Season {season:00}", "specialsFolderFormat": "Specials"})
	write(d, "downloadclient", downloadClients(o.masked, "tvCategory", "tv-sonarr"))
	write(d, "remotepathmapping", remotePaths())
	write(d, "indexer", syncedIndexers([]int{5000, 5030, 5040}))

	fixed := []string{"Undertow", "Saltwater Kings", "Eleven Bells", "Paper Planets", "Low Orbit", "Signal Fires", "Saltmarsh"}
	if !o.primary {
		fixed = []string{"Undertow", "Low Orbit"}
	}
	titles := genTitles(o.series, 2, fixed)
	var series []obj
	var onDisk []string
	uhd := 0
	for i, t := range titles {
		id := i + 1
		year := 2010 + i%16
		if t == "Undertow" {
			year = 2025
		}
		profile, qual := 1, find(sonarrQ, "WEBDL-1080p")
		if o.primary && uhd < 9 && (t == "Eleven Bells" || i%9 == 4) {
			profile, qual = 2, find(sonarrQ, "WEBDL-2160p")
			uhd++
		}
		folder := fmt.Sprintf("%s (%d)", t, year)
		path := "/media/tv/" + folder
		seasons := 1 + i%3
		perSeason := 6
		var eps, files []obj
		fileID := id * 1000
		for s := 1; s <= seasons; s++ {
			for e := 1; e <= perSeason; e++ {
				gone := (t == "Undertow" && s == 2 && e > 3) || (i%13 == 6 && s == seasons && e == perSeason)
				hasFile := !gone
				ep := obj{"id": id*1000 + s*100 + e, "seriesId": id, "tvdbId": 9000000 + id*1000 + s*100 + e, "episodeFileId": 0,
					"seasonNumber": s, "episodeNumber": e, "title": fmt.Sprintf("Episode %d", e), "airDate": fmt.Sprintf("%d-%02d-%02d", year, s+2, e*3),
					"airDateUtc": fmt.Sprintf("%d-%02d-%02dT21:00:00Z", year, s+2, e*3), "runtime": 52, "hasFile": hasFile, "monitored": true}
				if hasFile {
					fileID++
					name := fmt.Sprintf("%s - S%02dE%02d - Episode %d [%s].mkv", t, s, e, e, qual.name)
					fpath := fmt.Sprintf("%s/Season %02d/%s", path, s, name)
					f := obj{"id": fileID, "seriesId": id, "seasonNumber": s, "relativePath": fmt.Sprintf("Season %02d/%s", s, name), "path": fpath,
						"size": 2_200_000_000, "dateAdded": fmt.Sprintf("%d-%02d-%02dT23:00:00Z", year, s+2, e*3), "releaseGroup": "NTb",
						"quality": obj{"quality": qjson(qual, true), "revision": obj{"version": 1, "real": 0, "isRepack": false}}}
					if o.v4 {
						f["languages"] = []obj{{"id": 1, "name": "English"}}
						f["customFormatScore"] = 1650
						f["releaseType"] = "singleEpisode"
						// Sonarr's own reading of the file, as v4 returns it. The
						// import keeps it (v0.3.2), so "your copy" has facts
						// before StayArrwhile reads the file itself.
						mi := obj{"audioBitrate": 640000, "audioChannels": 5.1, "audioCodec": "EAC3", "audioLanguages": "eng", "audioStreamCount": 1,
							"videoBitDepth": 8, "videoBitrate": 6200000, "videoCodec": "h264", "videoFps": 23.976, "videoDynamicRange": "",
							"videoDynamicRangeType": "", "resolution": "1920x1080", "runTime": "52:00", "scanType": "Progressive", "subtitles": "eng"}
						if qual.name == "WEBDL-2160p" {
							mi["videoBitDepth"], mi["videoBitrate"], mi["videoCodec"], mi["resolution"] = 10, 15600000, "h265", "3840x2160"
							mi["videoDynamicRange"], mi["videoDynamicRangeType"] = "HDR", "DV HDR10"
							mi["audioCodec"] = "EAC3 Atmos"
						}
						f["mediaInfo"] = mi
					} else {
						f["language"] = obj{"id": 1, "name": "English"}
					}
					ep["episodeFileId"] = fileID
					files = append(files, f)
					onDisk = append(onDisk, fpath)
				}
				eps = append(eps, ep)
			}
		}
		write(d, "episode/"+strconv.Itoa(id), eps)
		write(d, "episodefile/"+strconv.Itoa(id), nonNilObj(files))
		var tags []int
		if t == "Saltmarsh" {
			tags = []int{2}
		}
		s := obj{"id": id, "title": t, "sortTitle": strings.ToLower(t), "status": "continuing", "ended": false,
			"overview": "An invented series from the StayArrwhile fixture.", "network": "Harbour TV", "airTime": "21:00",
			"images": []obj{image("poster", fmt.Sprintf("/s%06d.jpg", id))}, "seasons": seasonList(seasons), "year": year, "path": path,
			"qualityProfileId": profile, "seasonFolder": true, "monitored": true, "runtime": 52, "tvdbId": 400000 + id, "tvRageId": 0,
			"tvMazeId": 0, "firstAired": fmt.Sprintf("%d-03-03T00:00:00Z", year), "seriesType": "standard",
			"cleanTitle": strings.ToLower(strings.ReplaceAll(t, " ", "")), "imdbId": fmt.Sprintf("tt8%06d", id), "titleSlug": strings.ToLower(strings.ReplaceAll(t, " ", "-")),
			"rootFolderPath": "/media/tv", "certification": "TV-14", "genres": []string{"Drama"}, "tags": nonNil(tags),
			"added": "2024-05-01T10:00:00Z", "ratings": obj{"votes": 50, "value": 7.9},
			"statistics": obj{"seasonCount": seasons, "episodeFileCount": len(files), "episodeCount": len(eps), "totalEpisodeCount": len(eps), "sizeOnDisk": int64(len(files)) * 2_200_000_000},
		}
		if o.v4 {
			s["tmdbId"] = 700000 + id
			s["monitorNewItems"] = "all"
		} else {
			s["languageProfileId"] = 1
		}
		series = append(series, s)
	}
	write(d, "series", series)
	writeDisk(d, onDisk)
}

func seasonList(n int) []obj {
	var out []obj
	for s := 1; s <= n; s++ {
		out = append(out, obj{"seasonNumber": s, "monitored": true})
	}
	return out
}

func nonNilObj(v []obj) []obj {
	if v == nil {
		return []obj{}
	}
	return v
}

type lidarrOpts struct {
	dir, version string
	artists      int
	primary      bool
}

func lidarr(o lidarrOpts) {
	d := o.dir
	write(d, "system_status", status("Lidarr", o.version))
	write(d, "tag", []obj{})
	write(d, "rootfolder", []obj{{"id": 1, "name": "Music", "path": "/media/music", "defaultMetadataProfileId": 1, "defaultQualityProfileId": 1,
		"defaultMonitorOption": "all", "defaultNewItemMonitorOption": "all", "defaultTags": []int{}, "accessible": true, "freeSpace": 1979120929996}})
	types := func(names []string, on map[string]bool) []obj {
		var out []obj
		for i, n := range names {
			out = append(out, obj{"id": i + 1, "albumType": obj{"id": i, "name": n}, "allowed": on[n]})
		}
		return out
	}
	write(d, "metadataprofile", []obj{{"id": 1, "name": "Standard",
		"primaryAlbumTypes":   types([]string{"Album", "EP", "Single", "Broadcast", "Other"}, map[string]bool{"Album": true, "EP": true, "Single": true}),
		"secondaryAlbumTypes": types([]string{"Studio", "Compilation", "Soundtrack", "Spokenword", "Interview", "Audiobook", "Live", "Remix", "DJ-mix", "Mixtape/Street", "Demo"}, map[string]bool{"Studio": true, "Live": true}),
		"releaseStatuses":     []obj{{"id": 1, "releaseStatus": obj{"id": 0, "name": "Official"}, "allowed": true}},
	}})
	write(d, "qualityprofile", []obj{{"id": 1, "name": "Lossless", "upgradeAllowed": true, "cutoff": 6, "items": []obj{
		{"quality": obj{"id": 4, "name": "MP3-320"}, "items": []obj{}, "allowed": false},
		{"quality": obj{"id": 6, "name": "FLAC"}, "items": []obj{}, "allowed": true},
		{"quality": obj{"id": 7, "name": "ALAC"}, "items": []obj{}, "allowed": true},
	}, "minFormatScore": 0, "cutoffFormatScore": 0, "formatItems": []obj{}}})
	write(d, "delayprofile", delayProfiles())
	write(d, "config_naming", obj{"id": 1, "renameTracks": true, "replaceIllegalCharacters": true, "colonReplacementFormat": 4,
		"standardTrackFormat": "{Album Title} ({Release Year})/{track:00} - {Track Title}", "multiDiscTrackFormat": "{Album Title} ({Release Year})/{Medium Format} {medium:00}/{track:00} - {Track Title}",
		"artistFolderFormat": "{Artist Name}"})
	write(d, "downloadclient", []obj{})
	write(d, "remotepathmapping", []obj{})
	write(d, "indexer", []obj{})
	fixed := []string{"The Northern Arc", "Brightwater", "Moth & Lantern"}
	if !o.primary {
		fixed = fixed[:2]
	}
	names := genTitles(o.artists, 3, fixed)
	albumsOf := map[string][]string{"The Northern Arc": {"Lowland Static", "Copper Wire Hymns", "Tidewater", "Glass Weather", "Northern Arc Live at Pier Hall", "Nightswimmer"}}
	var artists []obj
	var onDisk []string
	for i, n := range names {
		id := i + 1
		path := "/media/music/" + n
		titles := albumsOf[n]
		if titles == nil {
			titles = []string{n + " I", n + " II"}
		}
		var albums, files []obj
		for j, at := range titles {
			aid := id*100 + j + 1
			albums = append(albums, obj{"id": aid, "title": at, "artistId": id, "foreignAlbumId": fmt.Sprintf("00000000-0000-4000-8000-%012d", aid),
				"monitored": true, "anyReleaseOk": true, "profileId": 1, "albumType": "Album", "secondaryTypes": []obj{},
				"releaseDate": fmt.Sprintf("%d-04-01T00:00:00Z", 2014+j*2)})
			if at == "Nightswimmer" {
				continue
			}
			for tr := 1; tr <= 2; tr++ {
				fp := fmt.Sprintf("%s/%s (%d)/%02d - Track %d.flac", path, at, 2014+j*2, tr, tr)
				files = append(files, obj{"id": aid*100 + tr, "artistId": id, "albumId": aid, "path": fp, "size": 31_000_000,
					"dateAdded": "2025-02-02T12:00:00Z", "quality": obj{"quality": obj{"id": 6, "name": "FLAC"}, "revision": obj{"version": 1, "real": 0, "isRepack": false}}})
				onDisk = append(onDisk, fp)
			}
		}
		write(d, "album/"+strconv.Itoa(id), albums)
		write(d, "trackfile/"+strconv.Itoa(id), files)
		artists = append(artists, obj{"id": id, "status": "continuing", "ended": false, "artistName": n,
			"foreignArtistId": fmt.Sprintf("00000000-0000-4000-9000-%012d", id), "overview": "An invented artist.", "artistType": "Group",
			"path": path, "qualityProfileId": 1, "metadataProfileId": 1, "monitored": true, "monitorNewItems": "all", "rootFolderPath": "/media/music",
			"genres": []string{"Folk"}, "cleanName": strings.ToLower(strings.ReplaceAll(n, " ", "")), "sortName": strings.ToLower(n), "tags": []int{},
			"added": "2024-06-01T10:00:00Z", "statistics": obj{"albumCount": len(albums), "trackFileCount": len(files), "trackCount": len(files), "sizeOnDisk": int64(len(files)) * 31_000_000}})
	}
	write(d, "artist", artists)
	writeDisk(d, onDisk)
}

type prowlarrOpts struct {
	dir, version    string
	masked, primary bool
	v2              bool
}

func prowlarr(o prowlarrOpts) {
	d := o.dir
	write(d, "system_status", status("Prowlarr", o.version))
	write(d, "tag", []obj{{"id": 1, "label": "flaresolverr"}})
	write(d, "indexerproxy", []obj{{"id": 1, "name": "FlareSolverr", "implementation": "FlareSolverr", "implementationName": "FlareSolverr",
		"configContract": "FlareSolverrSettings", "tags": []int{1},
		"fields": []obj{field("host", "http://192.0.2.20:8191/", "normal"), field("requestTimeout", 60, "normal")}}})
	type ix struct {
		name, impl, def, proto, base string
		enable                       bool
		tags                         []int
	}
	list := []ix{
		{"Harbour", "Newznab", "newznab", "usenet", "https://api.harbour.example", true, nil},
		{"Gull", "Newznab", "newznab", "usenet", "https://gull.example", true, nil},
		{"Lighthouse", "Cardigann", "lighthouse", "torrent", "", true, []int{1}},
		{"Breakwater", "Torznab", "torznab", "torrent", "https://breakwater.example", true, nil},
		{"Pier", "Cardigann", "pier", "torrent", "", false, nil},
	}
	switch {
	case o.v2:
		list = list[2:] // two Cardigann sites and a generic Torznab
	case !o.primary:
		list = list[:2]
	}
	var out []obj
	for i, x := range list {
		fields := []obj{}
		if x.base != "" {
			fields = append(fields, field("baseUrl", x.base, "normal"), field("apiPath", "/api", "normal"),
				field("apiKey", secretValue(o.masked, fmt.Sprintf("%skey%024d", strings.ToLower(x.name), i+1)), "apiKey"))
		} else {
			fields = append(fields, field("definitionFile", x.def, "normal"), field("username", "harbourhouse", "userName"),
				field("password", secretValue(o.masked, "cardigann-fixture-pass"), "password"))
		}
		out = append(out, obj{"id": i + 1, "name": x.name, "fields": fields, "implementationName": x.impl, "implementation": x.impl,
			"configContract": x.impl + "Settings", "tags": nonNil(x.tags), "definitionName": x.def, "enable": x.enable, "redirect": false,
			"supportsRss": true, "supportsSearch": true, "appProfileId": 1, "protocol": x.proto, "privacy": "private", "priority": 25,
			"added": "2024-03-01T10:00:00Z"})
		if o.v2 {
			last := out[len(out)-1]
			last["capabilities"] = obj{"limitsMax": 100, "limitsDefault": 100, "categories": []obj{{"id": 2000, "name": "Movies", "subCategories": []obj{}}},
				"supportsRawSearch": true, "searchParams": []string{"q"}, "tvSearchParams": []string{"q", "season", "ep"}, "movieSearchParams": []string{"q"},
				"musicSearchParams": []string{}, "bookSearchParams": []string{}}
			last["indexerUrls"] = []string{"https://" + strings.ToLower(x.name) + ".example/"}
			last["legacyUrls"] = []string{}
			last["description"] = "An invented " + x.name + " site."
			last["language"] = "en-US"
			last["encoding"] = "UTF-8"
			last["sortName"] = strings.ToLower(x.name)
			last["supportsPagination"] = false
			last["supportsRedirect"] = false
			last["downloadClientId"] = 0
		}
	}
	write(d, "indexer", out)
}

func bazarr(dir, version string, films, series int) {
	write(dir, "system_status", obj{"data": obj{"bazarr_version": version, "sonarr_version": "4.0.11.2680", "radarr_version": "5.14.0.9383",
		"operating_system": "Linux", "python_version": "3.12.7", "bazarr_directory": "/app/bin", "bazarr_config_directory": "/config",
		"start_time": 1763449200, "timezone": "Europe/London"}})
	write(dir, "system_languages_profiles", []obj{{"profileId": 1, "name": "English + Welsh", "cutoff": nil,
		"items": []obj{{"id": 1, "language": "en", "audio_exclude": "False", "hi": "False", "forced": "False"},
			{"id": 2, "language": "cy", "audio_exclude": "False", "hi": "False", "forced": "False"}},
		"mustContain": []string{}, "mustNotContain": []string{}, "originalFormat": false, "tag": nil}})
	write(dir, "system_languages", []obj{{"name": "English", "code2": "en", "code3": "eng", "enabled": true},
		{"name": "Welsh", "code2": "cy", "code3": "cym", "enabled": true}})
	var s, m []obj
	for i := 1; i <= series; i++ {
		s = append(s, obj{"sonarrSeriesId": i, "profileId": 1})
	}
	for i := 1; i <= films; i++ {
		m = append(m, obj{"radarrId": i, "profileId": 1})
	}
	write(dir, "series", obj{"data": s, "total": len(s)})
	write(dir, "movies", obj{"data": m, "total": len(m)})
}

type seerrOpts struct {
	dir, version, title string
	jellyfin            bool
	users, requests     int
}

func seerr(o seerrOpts) {
	d := o.dir
	write(d, "status", obj{"version": o.version, "commitTag": "v" + o.version, "updateAvailable": false, "commitsBehind": 0, "restartRequired": false})
	main := obj{"apiKey": "seerr-own-key-is-dropped-from-snapshots", //nolint:gosec // invented fixture value
		"applicationTitle": o.title, "applicationUrl": "", "csrfProtection": false,
		"cacheImages": false, "defaultPermissions": 32, "defaultQuotas": obj{"movie": obj{"quotaLimit": 3, "quotaDays": 7}, "tv": obj{"quotaLimit": 2, "quotaDays": 7}},
		"hideAvailable": false, "localLogin": true, "newPlexLogin": true, "region": "GB", "originalLanguage": "", "trustProxy": false,
		"partialRequestsEnabled": true, "locale": "en"}
	if o.jellyfin {
		main["mediaServerType"] = 2
	}
	if strings.HasPrefix(o.version, "3") {
		extra := obj{"blocklistLanguage": "", "blocklistRegion": "", "blocklistedTags": "", "blocklistedTagsLimit": 50,
			"discoverRegion": "", "enableSpecialEpisodes": false, "hideBlocklisted": false, "hideRequested": false,
			"mediaServerLogin": true, "streamingRegion": "GB", "versionCheck": true, "youtubeUrl": ""}
		for k, v := range extra {
			main[k] = v
		}
		delete(main, "csrfProtection")
		delete(main, "region")
		delete(main, "trustProxy")
	}
	write(d, "settings_main", main)
	userType := 1
	if o.jellyfin {
		userType = 3
	}
	people := []string{"H", "Sam", "Mia", "Theo"}
	var users []obj
	for i := 0; i <= o.users; i++ {
		id := i + 1
		name := people[i%len(people)]
		perms := 32 | 1024
		if i == 0 {
			perms = 2
		}
		u := obj{"id": id, "email": strings.ToLower(name) + "@home.lan", "username": nil, "userType": userType, "permissions": perms,
			"avatar": "/avatarproxy/" + strconv.Itoa(id), "createdAt": "2026-10-02T09:00:00.000Z", "updatedAt": "2026-11-01T09:00:00.000Z",
			"requestCount": 0, "displayName": name, "movieQuotaLimit": nil, "movieQuotaDays": nil, "tvQuotaLimit": nil, "tvQuotaDays": nil}
		if name == "Sam" {
			u["movieQuotaLimit"], u["movieQuotaDays"], u["tvQuotaLimit"], u["tvQuotaDays"] = 3, 7, 2, 7
		}
		if o.jellyfin {
			u["jellyfinUsername"] = strings.ToLower(name)
			u["jellyfinUserId"] = fmt.Sprintf("%032d", id)
		} else {
			u["plexUsername"] = strings.ToLower(name)
			u["plexId"] = 7000 + id
		}
		if strings.HasPrefix(o.version, "3") {
			u["avatarETag"], u["avatarVersion"], u["recoveryLinkExpirationDate"], u["warnings"] = nil, nil, nil, []string{}
		}
		users = append(users, u)
		write(d, "user_"+strconv.Itoa(id)+"_quota", obj{"movie": obj{"days": 7, "limit": 3, "used": i % 2, "remaining": 3 - i%2, "restricted": i > 0},
			"tv": obj{"days": 7, "limit": 2, "used": 0, "remaining": 2, "restricted": i > 0}})
	}
	var reqs []obj
	statuses := []int{5, 5, 5, 2, 1, 5, 3, 2}
	for i := 0; i < o.requests; i++ {
		by := users[1+i%max(o.users, 1)]
		kind := "movie"
		media := obj{"id": 500 + i, "mediaType": "movie", "tmdbId": 800000 + (i+1)*13, "status": 5, "createdAt": "2026-10-03T09:00:00.000Z"}
		var seasons []obj
		if i%4 == 3 {
			kind = "tv"
			media = obj{"id": 500 + i, "mediaType": "tv", "tmdbId": 700000 + i, "tvdbId": 400000 + i, "status": 4, "createdAt": "2026-10-03T09:00:00.000Z"}
			seasons = []obj{{"id": i, "seasonNumber": 1, "status": 2}}
		}
		reqs = append(reqs, obj{"id": i + 1, "status": statuses[i%len(statuses)], "createdAt": fmt.Sprintf("2026-10-%02dT09:00:00.000Z", 1+i%28),
			"updatedAt": "2026-11-01T09:00:00.000Z", "type": kind, "is4k": i%9 == 0, "serverId": 0, "profileId": 4, "rootFolder": "/media/films",
			"isAutoRequest": false, "media": media, "seasons": nonNilObj(seasons), "requestedBy": obj{"id": by["id"], "displayName": by["displayName"]},
			"modifiedBy": nil, "seasonCount": len(seasons)})
	}
	write(d, "user", users)
	write(d, "request", reqs)
}
