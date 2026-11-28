package cli

import "strings"

// fuzzyScore reports how well pattern matches text as a subsequence, and
// whether it matches at all.
//
// Higher is better. Consecutive matches and matches at word boundaries score
// more, so typing "ddpm" ranks "Denoising Diffusion Probabilistic Models" above
// a paper that merely contains those letters scattered about.
func fuzzyScore(text, pattern string) (int, bool) {
	if pattern == "" {
		return 0, true
	}
	lt, lp := strings.ToLower(text), strings.ToLower(pattern)

	// A plain substring hit is always the best kind of match.
	if i := strings.Index(lt, lp); i >= 0 {
		score := 1000 - i
		if i == 0 || isBoundary(lt[i-1]) {
			score += 200
		}
		return score, true
	}

	score, ti, streak := 0, 0, 0
	for pi := 0; pi < len(lp); pi++ {
		c := lp[pi]
		if c == ' ' {
			streak = 0
			continue
		}
		found := -1
		for ; ti < len(lt); ti++ {
			if lt[ti] == c {
				found = ti
				break
			}
		}
		if found < 0 {
			return 0, false
		}
		streak++
		score += streak * 3
		if found == 0 || isBoundary(lt[found-1]) {
			score += 15
		}
		ti++
	}
	// Shorter haystacks matching the same pattern are more likely the one meant.
	if len(lt) < 120 {
		score += (120 - len(lt)) / 8
	}
	return score, true
}

func isBoundary(b byte) bool {
	switch b {
	case ' ', '_', '-', '.', '/', ':', '(', '[', ',':
		return true
	}
	return false
}
