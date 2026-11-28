package cli

import (
	"testing"

	"github.com/srindot/paper-fetch/internal/paper"
)

func TestNeedsIdentifying(t *testing.T) {
	cases := []struct {
		title string
		conf  paper.Confidence
		want  bool
	}{
		{"Denoising Diffusion Probabilistic Models", paper.High, false},
		{"Denoising Diffusion Probabilistic Models", paper.Medium, false},
		{"TECT I AL Mi.'iORAITDUMS", paper.Low, true},
		{"Untitled", paper.High, true},
		{"", paper.High, true},
		{"   ", paper.High, true},
	}
	for _, c := range cases {
		got := needsIdentifying(&paper.Paper{Title: c.title}, c.conf)
		if got != c.want {
			t.Errorf("needsIdentifying(%q, %s) = %v, want %v", c.title, c.conf, got, c.want)
		}
	}
}

// A catalogue match must not replace what the user typed unless it really is
// the same paper.
func TestTitlesAgree(t *testing.T) {
	yes := [][2]string{
		{"Reinforcement learning in robotics: A survey", "reinforcement learning in robotics a survey"},
		{"Evaluation of the induced-velocity field of an idealized helicopter rotor",
			"evaluation of the induced velocity field of an idealized rotor"},
	}
	no := [][2]string{
		{"Deep residual learning for image recognition", "reinforcement learning in robotics"},
		{"A survey of helicopter aerodynamics", "autogenous welding in airplane construction"},
		{"anything at all", ""},
	}
	for _, c := range yes {
		if !titlesAgree(c[0], c[1]) {
			t.Errorf("titlesAgree(%q, %q) = false, want true", c[0], c[1])
		}
	}
	for _, c := range no {
		if titlesAgree(c[0], c[1]) {
			t.Errorf("titlesAgree(%q, %q) = true, want false", c[0], c[1])
		}
	}
}
