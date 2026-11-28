package contents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `# Contents

## vision

<!-- fetchpaper:Ho_2020_DDPM@vision -->
### Denoising Diffusion Probabilistic Models

**Jonathan Ho**

Abstract here.

<details><summary>BibTeX</summary>

` + "```bibtex\n@article{ho2020,}\n```" + `

</details>

My own note about why DDPM matters.

<!-- fetchpaper:He_2016_ResNet@vision -->
- [Deep Residual Learning](#deep-residual-learning) — Kaiming He, 2016

## robotics

<!-- fetchpaper:Ho_2020_DDPM@robotics -->
- [Denoising Diffusion Probabilistic Models](#denoising) — Jonathan Ho, 2020
`

func TestRemoveTakesOnlyWhatTheToolWrote(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, File), []byte(sample), 0o644)

	n, err := Remove(dir, "Ho_2020_DDPM")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("removed %d entries, want 2", n)
	}
	got, _ := os.ReadFile(filepath.Join(dir, File))
	s := string(got)

	for _, gone := range []string{"Ho_2020_DDPM", "Denoising Diffusion", "ho2020"} {
		if strings.Contains(s, gone) {
			t.Errorf("%q survived:\n%s", gone, s)
		}
	}
	for _, kept := range []string{"My own note about why DDPM matters.", "He_2016_ResNet", "Deep Residual"} {
		if !strings.Contains(s, kept) {
			t.Errorf("%q was removed but is not the tool's:\n%s", kept, s)
		}
	}
	if strings.Contains(s, "## robotics") {
		t.Errorf("an emptied section the tool created should go:\n%s", s)
	}
}

func TestRemoveOfAbsentPaperLeavesFileUntouched(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, File), []byte(sample), 0o644)
	if n, _ := Remove(dir, "Nobody_1900"); n != 0 {
		t.Errorf("removed %d", n)
	}
	got, _ := os.ReadFile(filepath.Join(dir, File))
	if string(got) != sample {
		t.Error("file changed although nothing was removed")
	}
}
