package parser

import (
	"strconv"
	"strings"
)

// Ported from Radarr's and Sonarr's ReleaseGroupParser.cs (GPL-3.0). The
// two have drifted apart, so films use Radarr's rules and episodes Sonarr's.
type groupRules struct {
	group, exception, exact, clean re
	exactFirst                     bool
	pre                            []substitution // the first that matches applies
}

var (
	filmGroups = groupRules{
		group:      mustRe(`-(?<releasegroup>[a-z0-9]+(?<part2>-[a-z0-9]+)?(?!.+?(?:480p|576p|720p|1080p|2160p)))(?<!(?:WEB-(DL|Rip)|Blu-Ray|480p|576p|720p|1080p|2160p|DTS-HD|DTS-X|DTS-MA|DTS-ES|-ES|-EN|-CAT|-ENG|-JAP|-GER|-FRA|-FRE|-ITA|-HDRip|\d{1,2}-bit|[ ._]\d{4}-\d{2}|-\d{2}|tmdb(id)?-(?<tmdbid>\d+)|(?<imdbid>tt\d{7,8}))(?:\k<part2>)?)(?:\b|[-._ ]|$)|[-._ ]\[(?<releasegroup>[a-z0-9]+)\]$`),
		exception:  mustRe(`(?<=[._ \[])(?<releasegroup>(Silence|afm72|Panda|Ghost|MONOLITH|Tigole|Joy|ImE|UTR|t3nzin|Anime Time|Project Angel|Hakata Ramen|HONE|GiLG|Vyndros|SEV|Garshasp|Kappa|Natty|RCVR|SAMPA|YOGI|r00t|EDGE2020|RZeroX|FreetheFish|Anna|Bandi|Qman|theincognito|HDO|DusIctv|DHD|CtrlHD|-ZR-|ADC|XZVN|RH|Kametsu|Celdra)(?=\]|\)))`),
		exact:      mustRe(`\b(?<releasegroup>KRaLiMaRKo|E\.N\.D|D\-Z0N3|Koten_Gars|BluDragon|ZØNEHD|HQMUX|VARYG|YIFY|YTS(.(MX|LT|AG))?|TMd|Eml HDTeam|LMain|DarQ|BEN THE MEN|TAoE|QxR|126811)\b`),
		clean:      mustRe(`(-(RP|1|NZBGeek|Obfuscated|Obfuscation|Scrambled|sample|Pre|postbot|xpost|Rakuv[a-z0-9]*|WhiteRev|BUYMORE|AsRequested|AlternativeToRequested|GEROV|Z0iDS3N|Chamele0n|4P|4Planet|AlteZachen|RePACKPOST))+$`),
		exactFirst: true,
	}
	episodeGroups = groupRules{
		pre:       episodePreSubstitutions,
		group:     mustRe(`-(?<releasegroup>[A-Za-zÀ-ÖØ-öø-ÿ0-9]+(?<part2>-[A-Za-zÀ-ÖØ-öø-ÿ0-9]+)?(?!.+?(?:HDTV|SDTV|480p|576p|720p|1080p|2160p)))(?<!(?:HDTV|SDTV|WEB-DL|Blu-Ray|480p|576p|720p|1080p|2160p|DTS-HD|DTS-X|DTS-MA|DTS-ES|-ES|-EN|-CAT|-GER|-FRA|-FRE|-ITA|\d{1,2}-bit|[ ._]\d{4}-\d{2}|-\d{2})(?:\k<part2>)?)(?:\b|[-._ ]|$)|[-._ ]\[(?<releasegroup>[A-Za-zÀ-ÖØ-öø-ÿ0-9]+)\]$`),
		exception: mustRe(`(?<=[._ \[])(?<releasegroup>(Joy|ImE|UTR|t3nzin|Anime Time|Project Angel|Hakata Ramen|HONE|Vyndros|SEV|Garshasp|Kappa|Natty|RCVR|SAMPA|YOGI|r00t|EDGE2020|Celdra)(?=\]|\)))`),
		exact:     mustRe(`(?:(?<releasegroup>Fight-BB|VARYG|E\.N\.D|KRaLiMaRKo|BluDragon|DarQ|KCRT|BEN[_. ]THE[_. ]MEN|TAoE|QxR|Vialle)\b)`),
		clean:     mustRe(`^(.*?[-._ ](S\d+E\d+)[-._ ])|(-(RP|1|NZBGeek|\[N-Z-B\]|Obfuscated|Scrambled|sample|Pre|postbot|xpost|Rakuv[a-z0-9]*|WhiteRev|BUYMORE|AsRequested|AlternativeToRequested|GEROV|Z0iDS3N|Chamele0n|4P|4Planet|AlteZachen|RePACKPOST))+$`),
	}

	invalidReleaseGroupRe = mustRe(`^([se]\d+|[0-9a-f]{8})$`)

	animeReleaseGroupRe = mustRe(`^(?:\[(?<subgroup>(?!\s).+?(?<!\s))\](?:_|-|\s|\.)?)`)

	websitePrefixRe = mustRe(`^(?:(?:\[|\()\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?<!Naruto-Kun\.)(?:[a-z]{2,6}\.[a-z]{2,6}|xn--[a-z0-9-]{4,}|[a-z]{2,})\b(?:\s*(?:\]|\))|[ -]{2,})[ -]*`)

	websitePostfixRe = mustRe(`(?:\[\s*)?(?:www\.)?[-a-z0-9-]{1,256}\.(?:xn--[a-z0-9-]{4,}|[a-z]{2,6})\b(?:\s*\])$`)

	cleanTorrentSuffixRe = mustRe(`\[(?:ettv|rartv|rarbg|cttv|publichd)\]$`)

	fileExtensionRe = mustRe(`\.[a-z0-9]{2,4}$`)

	hashRe = mustRe(`\[(?<hash>[0-9a-f]{8})\]`)
)

// knownExtensions are stripped from names before parsing.
var knownExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".ts": true, ".m2ts": true, ".wmv": true,
	".mov": true, ".mpg": true, ".mpeg": true, ".iso": true, ".img": true, ".vob": true, ".flv": true,
	".webm": true, ".divx": true, ".xvid": true, ".ogm": true, ".ogv": true, ".rmvb": true, ".rm": true,
	".nzb": true, ".torrent": true, ".par2": true, ".srt": true, ".sub": true, ".idx": true, ".ass": true,
	".ssa": true, ".flac": true, ".mp3": true, ".m4a": true, ".nfo": true, ".mk3d": true, ".strm": true,
	".dvr-ms": true, ".wtv": true, ".3gp": true,
}

// RemoveFileExtension strips a known media or download extension.
func RemoveFileExtension(title string) string {
	m := fileExtensionRe.find(title)
	if m.ok() && knownExtensions[strings.ToLower(m.String())] {
		return title[:m.index()]
	}
	return title
}

// ParseReleaseGroup returns a film release's group, or "" if none.
func ParseReleaseGroup(title string) string { return parseReleaseGroup(title, filmGroups) }

// ParseEpisodeReleaseGroup returns an episode release's group (Sonarr's rules).
func ParseEpisodeReleaseGroup(title string) string { return parseReleaseGroup(title, episodeGroups) }

func parseReleaseGroup(title string, rules groupRules) string {
	title = strings.TrimSpace(title)
	title = RemoveFileExtension(title)
	for _, sub := range rules.pre {
		var hit bool
		if title, hit = sub.apply(title); hit {
			break
		}
	}
	title = websitePrefixRe.replace(title, "")
	title = cleanTorrentSuffixRe.replace(title, "")

	if m := animeReleaseGroupRe.find(title); m.ok() {
		return m.group("subgroup")
	}
	title = rules.clean.replace(title, "")

	first, second := rules.exception, rules.exact
	if rules.exactFirst {
		first, second = second, first
	}
	if m := first.last(title); m.ok() {
		return m.group("releasegroup")
	}
	if m := second.last(title); m.ok() {
		return m.group("releasegroup")
	}
	if m := rules.group.last(title); m.ok() {
		g := m.group("releasegroup")
		if _, err := strconv.Atoi(g); err == nil {
			return ""
		}
		if invalidReleaseGroupRe.is(g) {
			return ""
		}
		return g
	}
	return ""
}

// ParseHash returns an anime-style CRC hash such as [ABCD1234].
func ParseHash(title string) string {
	return hashRe.last(title).group("hash")
}
