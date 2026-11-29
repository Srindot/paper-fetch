package cli

import (
	"os"
	"path/filepath"

	"github.com/srindot/paper-fetch/internal/paper"
)

// A project keeps its papers on one shelf, rather than scattering paper
// directories among its source files and chapters:
//
//	~/thesis/ch3/
//	└── literature_survey/
//	    ├── contents.md          every paper here, grouped by tag
//	    └── He_2016_Deep_Residual_Learning/
//	        ├── paper.pdf        hardlink to the library copy
//	        ├── fulltext.md      hardlink to the library copy
//	        ├── info.yaml
//	        ├── ref.bib
//	        └── notes.md         yours, local to this project
const litDir = "literature_survey"

// projectRoot normalises a directory to the project it belongs to. Standing
// inside literature_survey, or inside one paper's directory on it, still
// means the project above.
func projectRoot(dir string) string {
	d := filepath.Clean(dir)
	if paper.IsPaperDir(d) && filepath.Base(filepath.Dir(d)) == litDir {
		d = filepath.Dir(d)
	}
	if filepath.Base(d) == litDir {
		return filepath.Dir(d)
	}
	return d
}

// shelfOf is where a project's papers live.
func shelfOf(project string) string {
	return filepath.Join(projectRoot(project), litDir)
}

// projectOf names the project a filed copy belongs to. Copies filed before
// the shelf existed sit directly in the project, and are still recognised.
func projectOf(copyDir string) string {
	d := filepath.Dir(copyDir)
	if filepath.Base(d) == litDir {
		return filepath.Dir(d)
	}
	return d
}

// contentsDir is where a project's contents.md lives: on the shelf when there
// is one, otherwise beside papers filed the old way.
func contentsDir(dir string) string {
	if s := shelfOf(dir); isDir(s) {
		return s
	}
	return dir
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
