package decision

// OwnerAccepted reports whether misfit m is one the owner took a download's
// release with, so neither the size check while it downloads nor the
// import asks about it again. grabbed is the release as the download keeps
// it (downloads.release_json). It must carry a refusal of m's kind: one a
// grab by hand went over (the engine's rejection, kept with the grab), or
// one the owner kept on the size check's card ("Keep downloading" records
// each as a refusal, "Kept by you at its real size: …", with the real size
// as the candidate's, and the score and formats at that size). And what is
// judged now, the release at its real size or a file of it, must be no
// worse than what they took:
//   - a size no bigger than the candidate's, give or take FitMargin;
//   - for a format refusal, a score no lower than its score, no format
//     scored below zero that it didn't match then, and, when the size it
//     was taken at is known, no bigger a size either. Every custom format
//     refusal has the one code, so a grab by hand over a "-100 for x265"
//     format mustn't let in a copy that turns out to match "Size: over 10
//     GB" or "Upscaled" as well; and a size format scores 12 GB and 44.4 GB
//     alike, so one taken at 12 GB mustn't cover 44.4 GB.
//
// size, score and formats are what is judged now: its size, its score and
// the formats it matches.
func OwnerAccepted(grabbed Decision, m Misfit, size int64, score int, formats []FormatMatch) bool {
	if !grabbed.Has(m.Code) {
		return false
	}
	switch m.Code {
	case CodeSizeTooLarge:
		return grabbed.Candidate.Size > 0 && float64(size) <= float64(grabbed.Candidate.Size)*(1+FitMargin)
	case CodeScoreBelowMin:
		if score < grabbed.Score || grabbed.Candidate.Size > 0 && float64(size) > float64(grabbed.Candidate.Size)*(1+FitMargin) {
			return false
		}
		for _, f := range formats {
			if f.Score < 0 && !hasFormat(grabbed.Formats, f.ID) {
				return false
			}
		}
	}
	return true
}

// hasFormat reports whether a format is among a release's matched formats.
func hasFormat(formats []FormatMatch, id int) bool {
	for _, f := range formats {
		if f.ID == id {
			return true
		}
	}
	return false
}
