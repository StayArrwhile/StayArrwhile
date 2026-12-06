package decision

import "fmt"

// The runtimes, in minutes, a film or an episode whose runtime isn't known
// yet (TMDB has none for a title just announced) likely has. Its size
// limits are judged over the range, the minimum on the shortest and the
// maximum on the longest: a 300 GB or a 50 MB Bluray-1080p is refused, and
// a real release of any likely length isn't (a short film runs 30 minutes, a
// cartoon's episode 7, a feature-length episode 120). Before, such a title
// had no size limits at all.
const (
	FilmRuntimeShortest    = 30
	FilmRuntimeLongest     = 180
	EpisodeRuntimeShortest = 5
	EpisodeRuntimeLongest  = 120
)

// runtimeRange is the shortest and longest likely runtime of an item whose
// runtime isn't known, and what each is called in a reason.
func runtimeRange(it Item) (lo, hi float64, loOn, hiOn string) {
	if !it.IsEpisode() {
		return FilmRuntimeShortest, FilmRuntimeLongest,
			fmt.Sprintf("a film whose runtime isn't known (taken as %d minutes, the shortest likely)", FilmRuntimeShortest),
			fmt.Sprintf("a film whose runtime isn't known (taken as %d minutes, the longest likely)", FilmRuntimeLongest)
	}
	n := max(len(it.EpisodeIDs), len(it.Episodes), 1)
	what := map[bool]string{true: "1 episode", false: fmt.Sprintf("%d episodes", n)}[n == 1]
	return float64(EpisodeRuntimeShortest * n), float64(EpisodeRuntimeLongest * n),
		fmt.Sprintf("%s whose runtime isn't known (taken as %d min each, the shortest likely)", what, EpisodeRuntimeShortest),
		fmt.Sprintf("%s whose runtime isn't known (taken as %d min each, the longest likely)", what, EpisodeRuntimeLongest)
}
