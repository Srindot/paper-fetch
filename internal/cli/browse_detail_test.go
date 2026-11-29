package cli

import (
	"strings"
	"testing"
)

func TestPrettyBibLaysOutOneFieldPerLine(t *testing.T) {
	in := `@article{dodic2023numerical, title={Numerical Analysis, of Glauert}, volume={10}, DOI={10.3390/x}, journal={Aerospace}, year={2023} }`
	got := prettyBib(in)
	want := "@article{dodic2023numerical,\n  title={Numerical Analysis, of Glauert},\n  volume={10},\n  DOI={10.3390/x},\n  journal={Aerospace},\n  year={2023} \n}"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if strings.Count(got, "\n") < 5 {
		t.Error("not laid out")
	}
}

func TestPrettyBibLeavesLaidOutEntriesAlone(t *testing.T) {
	in := "@article{k,\n  title={T},\n  year={2020}\n}"
	if got := prettyBib(in); got != in {
		t.Errorf("rewrote an entry that was already laid out:\n%s", got)
	}
}
