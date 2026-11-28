package resolve

import "github.com/srindot/paper-fetch/internal/extract"

// firstPageTextFunc is a variable so that tests can supply saved text instead
// of running pdftotext over a real document.
var firstPageTextFunc = func(path string) (string, error) {
	return extract.FirstPage(path)
}
