package decision

// OwnerAccepted reports whether misfit m is one the owner took a download's
// release with, so neither the size check while it downloads nor the
// import asks about it again. grabbed is the release as the download keeps
// it (downloads.release_json). It must carry a refusal of m's kind: one a
// grab by hand went over (the engine's rejection, kept with the grab), or
// one the owner kept on the size check's card ("Keep downloading" records
// each as a refusal, "Kept by you at its real size: …", with the real size
// as the candidate's and the real score as its score). And size and score,
// the release's or a file's of it, must be no worse than then: a size no
// bigger than the candidate's (give or take FitMargin), a score no lower
// than its score. Bigger or lower is new, and asked about.
func OwnerAccepted(grabbed Decision, m Misfit, size int64, score int) bool {
	if !grabbed.Has(m.Code) {
		return false
	}
	switch m.Code {
	case CodeSizeTooLarge:
		return grabbed.Candidate.Size > 0 && float64(size) <= float64(grabbed.Candidate.Size)*(1+FitMargin)
	case CodeScoreBelowMin:
		return score >= grabbed.Score
	}
	return true
}
